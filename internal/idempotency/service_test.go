package idempotency

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
)

type memoryRecord struct {
	hash      []byte
	status    int
	body      []byte
	expiresAt time.Time
}

type memoryRepository struct {
	mu       sync.Mutex
	records  map[string]memoryRecord
	loadErr  error
	saveErr  error
	lastKey  string
	lastPath string
}

func newMemoryRepository() *memoryRepository {
	return &memoryRepository{records: map[string]memoryRecord{}}
}

func repositoryKey(organizationID, method, path, key string) string {
	return organizationID + "|" + method + "|" + path + "|" + key
}

func (r *memoryRepository) LoadIdempotency(_ context.Context, organizationID, method, path, key string, now time.Time) ([]byte, int, []byte, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.loadErr != nil {
		return nil, 0, nil, false, r.loadErr
	}
	record, found := r.records[repositoryKey(organizationID, method, path, key)]
	if !found || !record.expiresAt.After(now) {
		return nil, 0, nil, false, nil
	}
	return append([]byte(nil), record.hash...), record.status, append([]byte(nil), record.body...), true, nil
}

func (r *memoryRepository) SaveIdempotency(_ context.Context, organizationID, method, path, key string, hash []byte, status int, body []byte, expiresAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.saveErr != nil {
		return r.saveErr
	}
	composite := repositoryKey(organizationID, method, path, key)
	if _, exists := r.records[composite]; exists {
		return apperr.New(apperr.CodeConflict, "duplicate")
	}
	r.lastKey = key
	r.lastPath = path
	r.records[composite] = memoryRecord{hash: append([]byte(nil), hash...), status: status,
		body: append([]byte(nil), body...), expiresAt: expiresAt}
	return nil
}

func TestFingerprintIsDeterministicAndSensitiveToPayload(t *testing.T) {
	first := Fingerprint([]byte(`{"batch_id":"one","quantity":4}`))
	second := Fingerprint([]byte(`{"batch_id":"one","quantity":4}`))
	different := Fingerprint([]byte(`{"batch_id":"one","quantity":5}`))
	if len(first) != 32 {
		t.Fatalf("Fingerprint() length = %d, want 32", len(first))
	}
	if !bytes.Equal(first, second) {
		t.Fatal("same payload produced different fingerprints")
	}
	if bytes.Equal(first, different) {
		t.Fatal("different payload produced equal fingerprints")
	}
	first[0] ^= 0xff
	if bytes.Equal(first, second) {
		t.Fatal("Fingerprint() results unexpectedly share mutable memory")
	}
}

func TestLookupRequiresKeyBeforeRepositoryAccess(t *testing.T) {
	repo := newMemoryRepository()
	service := New(repo, time.Hour, func() time.Time { return time.Unix(100, 0) })
	_, _, found, err := service.Lookup(context.Background(), "org", "POST", "/path", "", []byte("request"))
	if found {
		t.Fatal("Lookup(empty key) found = true")
	}
	if !apperr.IsCode(err, apperr.CodeInvalid) {
		t.Fatalf("Lookup(empty key) error = %v, want invalid", err)
	}
	if len(repo.records) != 0 {
		t.Fatalf("repository records changed = %#v", repo.records)
	}
}

func TestStoreAndLookupRoundTripResponse(t *testing.T) {
	repo := newMemoryRepository()
	now := time.Date(2026, 8, 26, 0, 0, 0, 0, time.UTC)
	service := New(repo, 90*time.Minute, func() time.Time { return now })
	request := []byte(`{"project":"p1"}`)
	response := []byte(`{"reservation":"r1"}`)
	if err := service.Store(context.Background(), "org", "POST", "/reservations", "key-1", request, response, 201); err != nil {
		t.Fatalf("Store() error = %v", err)
	}
	status, loaded, found, err := service.Lookup(context.Background(), "org", "POST", "/reservations", "key-1", request)
	if err != nil {
		t.Fatalf("Lookup() error = %v", err)
	}
	if !found || status != 201 || !bytes.Equal(loaded, response) {
		t.Fatalf("Lookup() = status:%d body:%q found:%v", status, loaded, found)
	}
	loaded[0] = 'X'
	_, loadedAgain, _, err := service.Lookup(context.Background(), "org", "POST", "/reservations", "key-1", request)
	if err != nil {
		t.Fatalf("second Lookup() error = %v", err)
	}
	if bytes.Equal(loaded, loadedAgain) {
		t.Fatal("Lookup() returned shared response memory")
	}
	stored := repo.records[repositoryKey("org", "POST", "/reservations", "key-1")]
	if !stored.expiresAt.Equal(now.Add(90 * time.Minute)) {
		t.Fatalf("stored expiry = %v", stored.expiresAt)
	}
}

func TestLookupRejectsSameKeyWithDifferentRequest(t *testing.T) {
	repo := newMemoryRepository()
	service := New(repo, time.Hour, func() time.Time { return time.Unix(100, 0) })
	if err := service.Store(context.Background(), "org", "POST", "/arrival", "key", []byte("first"), []byte("ok"), 200); err != nil {
		t.Fatalf("Store() error = %v", err)
	}
	_, _, found, err := service.Lookup(context.Background(), "org", "POST", "/arrival", "key", []byte("second"))
	if found {
		t.Fatal("Lookup(conflict) found = true")
	}
	if !apperr.IsCode(err, apperr.CodeConflict) {
		t.Fatalf("Lookup(conflict) error = %v, want conflict", err)
	}
}

func TestStoreIgnoresNonSuccessfulResponses(t *testing.T) {
	repo := newMemoryRepository()
	service := New(repo, time.Hour, time.Now)
	statuses := []int{100, 199, 300, 400, 409, 500, 599}
	for _, status := range statuses {
		if err := service.Store(context.Background(), "org", "POST", "/path", "key", []byte("request"), []byte("error"), status); err != nil {
			t.Errorf("Store(status=%d) error = %v", status, err)
		}
	}
	if len(repo.records) != 0 {
		t.Fatalf("non-success responses stored: %#v", repo.records)
	}
}

func TestLookupReturnsNotFoundForMissingOrExpiredRecord(t *testing.T) {
	repo := newMemoryRepository()
	now := time.Unix(500, 0)
	service := New(repo, time.Hour, func() time.Time { return now })
	status, body, found, err := service.Lookup(context.Background(), "org", "GET", "/missing", "key", nil)
	if err != nil || found || status != 0 || body != nil {
		t.Fatalf("missing Lookup() = %d %q %v %v", status, body, found, err)
	}
	repo.records[repositoryKey("org", "GET", "/expired", "key")] = memoryRecord{
		hash: Fingerprint(nil), status: 200, body: []byte("old"), expiresAt: now.Add(-time.Second),
	}
	status, body, found, err = service.Lookup(context.Background(), "org", "GET", "/expired", "key", nil)
	if err != nil || found || status != 0 || body != nil {
		t.Fatalf("expired Lookup() = %d %q %v %v", status, body, found, err)
	}
}

func TestRepositoryErrorsPropagateUnchanged(t *testing.T) {
	wantLoad := errors.New("load unavailable")
	wantSave := errors.New("save unavailable")
	repo := newMemoryRepository()
	repo.loadErr = wantLoad
	repo.saveErr = wantSave
	service := New(repo, time.Hour, time.Now)
	_, _, _, err := service.Lookup(context.Background(), "org", "POST", "/path", "key", []byte("request"))
	if !errors.Is(err, wantLoad) {
		t.Fatalf("Lookup() error = %v, want %v", err, wantLoad)
	}
	err = service.Store(context.Background(), "org", "POST", "/path", "key", []byte("request"), []byte("response"), 200)
	if !errors.Is(err, wantSave) {
		t.Fatalf("Store() error = %v, want %v", err, wantSave)
	}
}

func TestConcurrentStoreAllowsOnlyOneOwnerOfAKey(t *testing.T) {
	repo := newMemoryRepository()
	service := New(repo, time.Hour, time.Now)
	start := make(chan struct{})
	errorsCh := make(chan error, 10)
	var group sync.WaitGroup
	for index := 0; index < 10; index++ {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			errorsCh <- service.Store(context.Background(), "org", "POST", "/path", "one-key",
				[]byte("request"), []byte("response"), 200)
		}()
	}
	close(start)
	group.Wait()
	close(errorsCh)
	successes := 0
	conflicts := 0
	for err := range errorsCh {
		switch {
		case err == nil:
			successes++
		case apperr.IsCode(err, apperr.CodeConflict):
			conflicts++
		default:
			t.Errorf("unexpected Store() error = %v", err)
		}
	}
	if successes != 1 || conflicts != 9 {
		t.Fatalf("concurrent stores successes=%d conflicts=%d", successes, conflicts)
	}
}
