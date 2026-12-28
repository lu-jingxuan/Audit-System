package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"audit-system/backend/internal/dataimport"
	"audit-system/backend/internal/organization"
	"audit-system/backend/internal/projects"
	"audit-system/backend/internal/storage"
)

// Workbench exposes the desktop capabilities available to the frontend.
type Workbench struct {
	db           *sql.DB
	projects     *projects.Store
	organization *organization.Store
	csvChecks    *dataimport.Store
}

type BackendHealth struct {
	SQLiteVersion string `json:"sqliteVersion"`
}

// OpenWorkbench gives the desktop entry point ownership of the SQLite pool.
func OpenWorkbench(ctx context.Context, dataSource string) (*Workbench, func() error, error) {
	db, err := storage.OpenSQLite(dataSource)
	if err != nil {
		return nil, nil, fmt.Errorf("open SQLite: %w", err)
	}

	catalog, err := projects.Open(ctx, db)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	units, err := organization.Open(ctx, db)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	csvChecks, err := dataimport.Open(ctx, db)
	if err != nil {
		db.Close()
		return nil, nil, err
	}
	return &Workbench{db: db, projects: catalog, organization: units, csvChecks: csvChecks}, db.Close, nil
}

// Health verifies that the Go process can execute a SQLite query.
func (w *Workbench) Health(ctx context.Context) (BackendHealth, error) {
	var health BackendHealth
	if err := w.db.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&health.SQLiteVersion); err != nil {
		return BackendHealth{}, fmt.Errorf("query SQLite version: %w", err)
	}
	slog.Info("Audit System backend connected", "sqlite", health.SQLiteVersion)
	return health, nil
}

func (w *Workbench) ListProjects(ctx context.Context) ([]projects.Project, error) {
	list, err := w.projects.List(ctx)
	if err == nil {
		slog.Info("Audit project catalog loaded", "count", len(list))
	}
	return list, err
}

func (w *Workbench) CreateProject(ctx context.Context, name string, auditYear int) (projects.Project, error) {
	return w.projects.Create(ctx, name, auditYear)
}

func (w *Workbench) DeleteProject(ctx context.Context, id int64, name string, auditYear int) error {
	hasUnits, err := w.organization.HasUnits(ctx, id)
	if err != nil {
		return err
	}
	if hasUnits {
		return errors.New("该项目已有集团组织，暂不能删除。")
	}
	return w.projects.Delete(ctx, id, name, auditYear)
}

func (w *Workbench) ListOrganizationUnits(ctx context.Context, projectID int64) ([]organization.Unit, error) {
	return w.organization.List(ctx, projectID)
}

func (w *Workbench) SaveOrganizationUnit(ctx context.Context, projectID int64, id int64, input organization.UnitInput) (organization.Unit, error) {
	return w.organization.Save(ctx, projectID, id, input)
}

func (w *Workbench) ListEquityRelationships(ctx context.Context, projectID int64, year int) (organization.EquityRegister, error) {
	return w.organization.ListEquity(ctx, projectID, year)
}

func (w *Workbench) SaveEquityRelationship(ctx context.Context, projectID, id int64, input organization.EquityInput) (int64, error) {
	return w.organization.SaveEquity(ctx, projectID, id, input)
}

func (w *Workbench) ListConsolidationScopes(ctx context.Context, projectID, nodeID int64) ([]organization.ScopeVersion, error) {
	return w.organization.ListScopes(ctx, projectID, nodeID)
}

func (w *Workbench) SaveConsolidationScope(ctx context.Context, projectID, nodeID, baseVersion int64, members []organization.ScopeMemberInput) (int64, error) {
	return w.organization.SaveScope(ctx, projectID, nodeID, baseVersion, members)
}

func (w *Workbench) ConfirmConsolidationScope(ctx context.Context, projectID, nodeID, versionID int64, reviewer string) error {
	return w.organization.ConfirmScope(ctx, projectID, nodeID, versionID, reviewer)
}

func (w *Workbench) ListLedgerMappings(ctx context.Context, projectID int64) ([]organization.LedgerMapping, error) {
	return w.organization.ListLedgerMappings(ctx, projectID)
}

func (w *Workbench) SaveLedgerMapping(ctx context.Context, projectID, id int64, input organization.LedgerMappingInput) (int64, error) {
	return w.organization.SaveLedgerMapping(ctx, projectID, id, input)
}

func (w *Workbench) CheckVoucherCSV(ctx context.Context, projectID, mappingID int64, encoded string) (dataimport.Report, error) {
	return w.csvChecks.Check(ctx, projectID, mappingID, encoded)
}

func (w *Workbench) CheckVoucherFile(ctx context.Context, projectID, mappingID int64, extension, encoded string) (dataimport.Report, error) {
	return w.csvChecks.CheckFile(ctx, projectID, mappingID, extension, encoded)
}

func (w *Workbench) ConfirmVoucherFile(ctx context.Context, projectID, mappingID int64, name, extension, encoded, reviewKey, reason string) (dataimport.BatchConfirmation, error) {
	return w.csvChecks.ConfirmVoucherFile(ctx, projectID, mappingID, name, extension, encoded, reviewKey, reason)
}

func (w *Workbench) ListVoucherBatches(ctx context.Context, projectID int64) ([]dataimport.VoucherBatch, error) {
	return w.csvChecks.ListVoucherBatches(ctx, projectID)
}

func (w *Workbench) ListVoucherLines(ctx context.Context, projectID, batchID int64, offset int) ([]dataimport.VoucherLine, error) {
	return w.csvChecks.ListVoucherLines(ctx, projectID, batchID, offset)
}

func (w *Workbench) GetVoucherDetail(ctx context.Context, projectID, batchID int64, fileLine int) (dataimport.VoucherDetail, error) {
	return w.csvChecks.GetVoucherDetail(ctx, projectID, batchID, fileLine)
}

func (w *Workbench) CheckNamedVoucherFile(ctx context.Context, projectID, mappingID int64, name, extension, encoded string) (dataimport.Report, error) {
	return w.csvChecks.CheckNamedVoucherFile(ctx, projectID, mappingID, name, extension, encoded)
}

func (w *Workbench) ListVoucherChecks(ctx context.Context, projectID int64, offset int) (dataimport.VoucherCheckPage, error) {
	return w.csvChecks.ListVoucherChecks(ctx, projectID, offset)
}

func (w *Workbench) CheckBalanceFile(ctx context.Context, projectID, mappingID int64, extension, encoded string) (dataimport.BalanceReview, error) {
	return w.csvChecks.CheckBalances(ctx, projectID, mappingID, extension, encoded)
}

func (w *Workbench) ConfirmBalanceFile(ctx context.Context, projectID, mappingID int64, name, extension, encoded, reviewKey string) (int64, error) {
	return w.csvChecks.ConfirmBalances(ctx, projectID, mappingID, name, extension, encoded, reviewKey)
}

func (w *Workbench) ListBalanceBatches(ctx context.Context, projectID int64) ([]dataimport.BalanceBatch, error) {
	return w.csvChecks.ListBalanceBatches(ctx, projectID)
}

func (w *Workbench) ListBalanceRows(ctx context.Context, projectID, batchID int64, offset int) ([]dataimport.BalanceRow, error) {
	return w.csvChecks.ListBalanceRows(ctx, projectID, batchID, offset)
}

func (w *Workbench) LinkBalanceVouchers(ctx context.Context, projectID, batchID int64, account string, offset int) (dataimport.BalanceLink, error) {
	return w.csvChecks.LinkBalanceVouchers(ctx, projectID, batchID, account, offset)
}

func (w *Workbench) SearchVouchers(ctx context.Context, projectID int64, filter dataimport.VoucherFilter, offset int) (dataimport.VoucherSearchResult, error) {
	return w.csvChecks.SearchVouchers(ctx, projectID, filter, offset)
}
