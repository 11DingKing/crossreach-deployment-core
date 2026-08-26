package worker

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/11DingKing/crossreach-deployment-core/internal/domain"
	"github.com/11DingKing/crossreach-deployment-core/internal/repository"
)

type ArrivalReconciler struct {
	deliveries repository.Deliveries
	projects   repository.Projects
}

func detachedHandler(handler Handler) Handler {
	return func(ctx context.Context, job domain.Job) error {
		return handler(context.WithoutCancel(ctx), job)
	}
}

func NewArrivalReconciler(deliveries repository.Deliveries, projects repository.Projects) *ArrivalReconciler {
	return &ArrivalReconciler{deliveries: deliveries, projects: projects}
}

func (r *ArrivalReconciler) Handle(ctx context.Context, job domain.Job) error {
	var payload struct {
		BatchID   string `json:"batch_id"`
		ProjectID string `json:"project_id"`
	}
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return fmt.Errorf("decode arrival reconciliation payload: %w", err)
	}
	if payload.BatchID == "" || payload.ProjectID == "" {
		return fmt.Errorf("arrival reconciliation payload is incomplete")
	}
	batch, err := r.deliveries.GetBatch(ctx, payload.BatchID)
	if err != nil {
		return fmt.Errorf("load reconciled batch: %w", err)
	}
	if batch.ProjectID != payload.ProjectID {
		return fmt.Errorf("arrival batch belongs to another project")
	}
	if batch.Status != domain.BatchArrived && batch.Status != domain.BatchInstalling && batch.Status != domain.BatchOperational {
		return fmt.Errorf("arrival state was not committed before reconciliation: %s", batch.Status)
	}
	project, err := r.projects.GetProject(ctx, payload.ProjectID)
	if err != nil {
		return fmt.Errorf("load reconciled project: %w", err)
	}
	if project.ContractStage != domain.ContractDelivering && project.ContractStage != domain.ContractWarranty {
		return fmt.Errorf("project contract stage %s cannot reconcile arrival", project.ContractStage)
	}
	return nil
}

func DefaultHandlers(deliveries repository.Deliveries, projects repository.Projects) map[string]Handler {
	reconciler := NewArrivalReconciler(deliveries, projects)
	return map[string]Handler{
		"reconcile_arrival": reconciler.Handle,
	}
}
