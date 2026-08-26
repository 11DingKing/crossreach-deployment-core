package sqlite

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/11DingKing/crossreach-deployment-core/internal/apperr"
	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
)

func (s *Store) CreateProject(ctx context.Context, project domain.Project, site domain.Site, audit domain.AuditEvent) error {
	return inTx(ctx, s.db, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO projects(id,code,owner_organization_id,partner_organization_id,beneficiary_organization_id,region,contract_stage,status,version,created_at,updated_at)
VALUES(?,?,?,?,?,?,?,?,?,?,?)`, project.ID, project.Code, project.OwnerOrganizationID,
			project.PartnerOrganizationID, project.BeneficiaryID, project.Region,
			project.ContractStage, project.Status, project.Version, unix(project.CreatedAt), unix(project.UpdatedAt))
		if err != nil {
			return classifyDB("insert project", err)
		}
		_, err = tx.ExecContext(ctx, `
INSERT INTO sites(id,project_id,name,country_code,power_ready,network_ready,safety_ready,version,updated_at)
VALUES(?,?,?,?,?,?,?,?,?)`, site.ID, site.ProjectID, site.Name, site.CountryCode,
			boolInt(site.PowerReady), boolInt(site.NetworkReady), boolInt(site.SafetyReady), site.Version, unix(site.UpdatedAt))
		if err != nil {
			return classifyDB("insert project site", err)
		}
		return insertAudit(ctx, tx, audit)
	})
}

func (s *Store) GetProject(ctx context.Context, id string) (domain.Project, error) {
	var project domain.Project
	var created, updated int64
	err := s.db.QueryRowContext(ctx, `
SELECT id,code,owner_organization_id,partner_organization_id,beneficiary_organization_id,region,contract_stage,status,version,created_at,updated_at
FROM projects WHERE id=?`, id).Scan(&project.ID, &project.Code, &project.OwnerOrganizationID,
		&project.PartnerOrganizationID, &project.BeneficiaryID, &project.Region,
		&project.ContractStage, &project.Status, &project.Version, &created, &updated)
	if err != nil {
		return domain.Project{}, classifyDB("get project", err)
	}
	project.CreatedAt = fromUnix(created)
	project.UpdatedAt = fromUnix(updated)
	return project, nil
}

func (s *Store) ListProjects(ctx context.Context, status string, principal domain.Principal, limit int, cursor string) ([]domain.Project, string, error) {
	if limit <= 0 || limit > 100 {
		limit = 25
	}
	before := time.Now().Add(24 * time.Hour).UnixMilli()
	if cursor != "" {
		value, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil {
			return nil, "", apperr.New(apperr.CodeInvalid, "invalid project cursor")
		}
		before = value
	}
	query := `
SELECT id,code,owner_organization_id,partner_organization_id,beneficiary_organization_id,region,contract_stage,status,version,created_at,updated_at
FROM projects
WHERE updated_at < ? AND region=?
  AND (?='' OR status=?)
  AND (? IN (owner_organization_id,partner_organization_id,beneficiary_organization_id) OR ?='independent_inspector')
ORDER BY updated_at DESC LIMIT ?`
	rows, err := s.db.QueryContext(ctx, query, before, principal.Region, status, status,
		principal.OrganizationID, principal.Role, limit+1)
	if err != nil {
		return nil, "", classifyDB("list projects", err)
	}
	defer rows.Close()
	var projects []domain.Project
	for rows.Next() {
		var p domain.Project
		var created, updated int64
		if err := rows.Scan(&p.ID, &p.Code, &p.OwnerOrganizationID, &p.PartnerOrganizationID,
			&p.BeneficiaryID, &p.Region, &p.ContractStage, &p.Status, &p.Version,
			&created, &updated); err != nil {
			return nil, "", classifyDB("scan project", err)
		}
		p.CreatedAt, p.UpdatedAt = fromUnix(created), fromUnix(updated)
		projects = append(projects, p)
	}
	if err := rows.Err(); err != nil {
		return nil, "", classifyDB("iterate projects", err)
	}
	next := ""
	if len(projects) > limit {
		next = strconv.FormatInt(projects[limit-1].UpdatedAt.UnixMilli(), 10)
		projects = projects[:limit]
	}
	return projects, next, nil
}

func (s *Store) TransitionProject(ctx context.Context, id string, version int64, status domain.ProjectStatus, stage domain.ContractStage, audit domain.AuditEvent) (domain.Project, error) {
	var updated domain.Project
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE projects SET status=?,contract_stage=?,version=version+1,updated_at=? WHERE id=? AND version=?`,
			status, stage, unix(audit.CreatedAt), id, version)
		if err != nil {
			return classifyDB("transition project", err)
		}
		count, _ := result.RowsAffected()
		if count != 1 {
			return apperr.New(apperr.CodeConflict, "project version changed")
		}
		if err := insertAudit(ctx, tx, audit); err != nil {
			return err
		}
		return scanProject(tx.QueryRowContext(ctx, `
SELECT id,code,owner_organization_id,partner_organization_id,beneficiary_organization_id,region,contract_stage,status,version,created_at,updated_at
FROM projects WHERE id=?`, id), &updated)
	})
	return updated, err
}

func (s *Store) ForceTransitionProject(ctx context.Context, id string, status domain.ProjectStatus, stage domain.ContractStage, audit domain.AuditEvent) (domain.Project, error) {
	var updated domain.Project
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE projects SET status=?,contract_stage=?,version=version+1,updated_at=? WHERE id=?`,
			status, stage, unix(audit.CreatedAt), id)
		if err != nil {
			return classifyDB("force transition project", err)
		}
		count, _ := result.RowsAffected()
		if count != 1 {
			return apperr.New(apperr.CodeNotFound, "project is unavailable")
		}
		if err := insertAudit(ctx, tx, audit); err != nil {
			return err
		}
		return scanProject(tx.QueryRowContext(ctx, `
SELECT id,code,owner_organization_id,partner_organization_id,beneficiary_organization_id,region,contract_stage,status,version,created_at,updated_at
FROM projects WHERE id=?`, id), &updated)
	})
	return updated, err
}

func scanProject(row *sql.Row, project *domain.Project) error {
	var created, updated int64
	if err := row.Scan(&project.ID, &project.Code, &project.OwnerOrganizationID,
		&project.PartnerOrganizationID, &project.BeneficiaryID, &project.Region,
		&project.ContractStage, &project.Status, &project.Version, &created, &updated); err != nil {
		return classifyDB("scan project", err)
	}
	project.CreatedAt, project.UpdatedAt = fromUnix(created), fromUnix(updated)
	return nil
}

func (s *Store) GetSite(ctx context.Context, id string) (domain.Site, error) {
	var site domain.Site
	var power, network, safety int
	var updated int64
	err := s.db.QueryRowContext(ctx, `
SELECT id,project_id,name,country_code,power_ready,network_ready,safety_ready,version,updated_at
FROM sites WHERE id=?`, id).Scan(&site.ID, &site.ProjectID, &site.Name, &site.CountryCode,
		&power, &network, &safety, &site.Version, &updated)
	if err != nil {
		return domain.Site{}, classifyDB("get site", err)
	}
	site.PowerReady, site.NetworkReady, site.SafetyReady = power == 1, network == 1, safety == 1
	site.UpdatedAt = fromUnix(updated)
	return site, nil
}

func (s *Store) UpdateSiteReadiness(ctx context.Context, site domain.Site, version int64, audit domain.AuditEvent) (domain.Site, error) {
	err := inTx(ctx, s.db, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `
UPDATE sites SET power_ready=?,network_ready=?,safety_ready=?,version=version+1,updated_at=? WHERE id=? AND version=?`,
			boolInt(site.PowerReady), boolInt(site.NetworkReady), boolInt(site.SafetyReady),
			unix(site.UpdatedAt), site.ID, version)
		if err != nil {
			return classifyDB("update site readiness", err)
		}
		count, _ := result.RowsAffected()
		if count != 1 {
			return apperr.New(apperr.CodeConflict, "site version changed")
		}
		return insertAudit(ctx, tx, audit)
	})
	if err != nil {
		return domain.Site{}, err
	}
	return s.GetSite(ctx, site.ID)
}
