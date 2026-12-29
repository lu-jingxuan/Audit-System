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

func (w *Workbench) PreviewLargeSamples(ctx context.Context, projectID int64, criteria dataimport.LargeSampleCriteria, offset int) (dataimport.LargeSamplePage, error) {
	return w.csvChecks.PreviewLargeSamples(ctx, projectID, criteria, offset)
}

func (w *Workbench) SaveLargeSamples(ctx context.Context, projectID int64, criteria dataimport.LargeSampleCriteria, snapshot string) (int64, error) {
	return w.csvChecks.SaveLargeSamples(ctx, projectID, criteria, snapshot)
}

func (w *Workbench) ListLargeSampleRuns(ctx context.Context, projectID int64) ([]dataimport.LargeSampleRun, error) {
	return w.csvChecks.ListLargeSampleRuns(ctx, projectID)
}

func (w *Workbench) ListLargeSamples(ctx context.Context, projectID, runID int64, offset int) (dataimport.LargeSamplePage, error) {
	return w.csvChecks.ListLargeSamples(ctx, projectID, runID, offset)
}

func (w *Workbench) SaveLargeSampleNote(ctx context.Context, projectID, runID, sampleID int64, previous, note string) (string, error) {
	return w.csvChecks.SaveLargeSampleNote(ctx, projectID, runID, sampleID, previous, note)
}

func (w *Workbench) PreviewRandomSamples(ctx context.Context, projectID int64, criteria dataimport.RandomSampleCriteria, offset int) (dataimport.RandomSamplePreview, error) {
	return w.csvChecks.PreviewRandomSamples(ctx, projectID, criteria, offset)
}
func (w *Workbench) SaveRandomSamples(ctx context.Context, projectID int64, criteria dataimport.RandomSampleCriteria, snapshot string) (int64, error) {
	return w.csvChecks.SaveRandomSamples(ctx, projectID, criteria, snapshot)
}
func (w *Workbench) ListRandomSampleRuns(ctx context.Context, projectID int64) ([]dataimport.RandomSampleRun, error) {
	return w.csvChecks.ListRandomSampleRuns(ctx, projectID)
}
func (w *Workbench) VerifyRandomSampleRun(ctx context.Context, projectID, runID int64) (bool, error) {
	return w.csvChecks.VerifyRandomSampleRun(ctx, projectID, runID)
}

func (w *Workbench) SaveSampleInspection(ctx context.Context, projectID, runID, sampleID int64, inspection dataimport.SampleInspection) (dataimport.SampleInspection, error) {
	return w.csvChecks.SaveSampleInspection(ctx, projectID, runID, sampleID, inspection)
}

func (w *Workbench) DeleteSampleRun(ctx context.Context, projectID, runID int64) error {
	return w.csvChecks.DeleteSampleRun(ctx, projectID, runID)
}

func (w *Workbench) DeleteOrganizationUnit(ctx context.Context, projectID, unitID int64) error {
	return w.organization.DeleteUnit(ctx, projectID, unitID)
}

func (w *Workbench) DeleteEquityRelationship(ctx context.Context, projectID, relationshipID int64) error {
	return w.organization.DeleteEquity(ctx, projectID, relationshipID)
}

func (w *Workbench) DeleteConsolidationScope(ctx context.Context, projectID, nodeID, versionID int64) error {
	return w.organization.DeleteScope(ctx, projectID, nodeID, versionID)
}

func (w *Workbench) DeleteLedgerMapping(ctx context.Context, projectID, mappingID int64) error {
	return w.csvChecks.DeleteUnusedLedgerMapping(ctx, projectID, mappingID)
}

func (w *Workbench) DeleteVoucherBatch(ctx context.Context, projectID, batchID int64) error {
	return w.csvChecks.DeleteVoucherBatch(ctx, projectID, batchID)
}

func (w *Workbench) CheckCounterpartyFile(ctx context.Context, projectID, mappingID int64, extension, encoded string) (dataimport.BalanceReview, error) {
	return w.csvChecks.CheckCounterpartyFile(ctx, projectID, mappingID, extension, encoded)
}

func (w *Workbench) ConfirmCounterpartyFile(ctx context.Context, projectID, mappingID int64, name, extension, encoded, reviewKey string) (int64, error) {
	return w.csvChecks.ConfirmCounterpartyFile(ctx, projectID, mappingID, name, extension, encoded, reviewKey)
}

func (w *Workbench) ListCounterpartyBatches(ctx context.Context, projectID int64) ([]dataimport.CounterpartyBatch, error) {
	return w.csvChecks.ListCounterpartyBatches(ctx, projectID)
}

func (w *Workbench) ListCounterpartySummary(ctx context.Context, projectID, batchID int64, kind, flag string, offset int) (dataimport.CounterpartyPage, error) {
	return w.csvChecks.ListCounterpartySummary(ctx, projectID, batchID, kind, flag, offset)
}

func (w *Workbench) ListCounterpartySource(ctx context.Context, projectID, batchID int64, groupID, offset int) (dataimport.CounterpartyLinePage, error) {
	return w.csvChecks.ListCounterpartySource(ctx, projectID, batchID, groupID, offset)
}

func (w *Workbench) CheckSettlementFile(ctx context.Context, projectID, mappingID int64, extension, encoded string) (dataimport.SettlementReview, error) {
	return w.csvChecks.CheckSettlementFile(ctx, projectID, mappingID, extension, encoded)
}

func (w *Workbench) ConfirmSettlementFile(ctx context.Context, projectID, mappingID int64, name, extension, encoded, reviewKey string) (int64, error) {
	return w.csvChecks.ConfirmSettlementFile(ctx, projectID, mappingID, name, extension, encoded, reviewKey)
}

func (w *Workbench) ListSettlementScopes(ctx context.Context, projectID int64) ([]dataimport.SettlementScope, error) {
	return w.csvChecks.ListSettlementScopes(ctx, projectID)
}

func (w *Workbench) ListSettlementItems(ctx context.Context, projectID, scopeID int64, recordType string, paymentID int64, offset int) (dataimport.SettlementPage, error) {
	return w.csvChecks.ListSettlementItems(ctx, projectID, scopeID, recordType, paymentID, offset)
}

func (w *Workbench) AllocateSettlement(ctx context.Context, projectID, paymentID int64, entries []dataimport.SettlementInput, note string) error {
	return w.csvChecks.AllocateSettlement(ctx, projectID, paymentID, entries, note)
}

func (w *Workbench) ListSettlementHistory(ctx context.Context, projectID, paymentID int64, offset int) (dataimport.SettlementHistory, error) {
	return w.csvChecks.ListSettlementHistory(ctx, projectID, paymentID, offset)
}

func (w *Workbench) ReverseSettlement(ctx context.Context, projectID, allocationID int64, reason string) error {
	return w.csvChecks.ReverseSettlement(ctx, projectID, allocationID, reason)
}

func (w *Workbench) CheckOpeningCarryover(ctx context.Context, projectID, mappingID int64, extension, encoded string, fifo bool, assumption string) (dataimport.CarryoverReview, error) {
	return w.csvChecks.CheckOpeningCarryover(ctx, projectID, mappingID, extension, encoded, fifo, assumption)
}

func (w *Workbench) ConfirmOpeningCarryover(ctx context.Context, projectID, mappingID int64, name, extension, encoded, reviewKey string, fifo bool, assumption string) (int64, error) {
	return w.csvChecks.ConfirmOpeningCarryover(ctx, projectID, mappingID, name, extension, encoded, reviewKey, fifo, assumption)
}

func (w *Workbench) ListOpeningCarryovers(ctx context.Context, projectID int64) ([]dataimport.CarryoverRun, error) {
	return w.csvChecks.ListOpeningCarryovers(ctx, projectID)
}

func (w *Workbench) ListCarryoverTotals(ctx context.Context, projectID, id int64, onlyDifferences bool, offset int) (dataimport.CarryoverTotalsPage, error) {
	return w.csvChecks.ListCarryoverTotals(ctx, projectID, id, onlyDifferences, offset)
}

func (w *Workbench) ListCarryoverLines(ctx context.Context, projectID, id int64, category string, offset int) (dataimport.CarryoverLinesPage, error) {
	return w.csvChecks.ListCarryoverLines(ctx, projectID, id, category, offset)
}

func (w *Workbench) CreateAgingRun(ctx context.Context, projectID int64, request dataimport.AgingRequest) (int64, error) {
	return w.csvChecks.CreateAgingRun(ctx, projectID, request)
}

func (w *Workbench) ListAgingRuns(ctx context.Context, projectID int64) ([]dataimport.AgingRun, error) {
	return w.csvChecks.ListAgingRuns(ctx, projectID)
}

func (w *Workbench) ReadAgingTotals(ctx context.Context, projectID, id int64) ([]dataimport.AgingTotals, error) {
	return w.csvChecks.ReadAgingTotals(ctx, projectID, id)
}

func (w *Workbench) ListAgingLines(ctx context.Context, projectID, id int64, groupID int, bucket string, offset int) (dataimport.AgingLinePage, error) {
	return w.csvChecks.ListAgingLines(ctx, projectID, id, groupID, bucket, offset)
}

func (w *Workbench) CreateConfirmationBatch(ctx context.Context, projectID int64, name, cutoff string, counterpartyIDs, agingIDs []int64) (int64, error) {
	return w.csvChecks.CreateConfirmationBatch(ctx, projectID, name, cutoff, counterpartyIDs, agingIDs)
}

func (w *Workbench) ListConfirmationBatches(ctx context.Context, projectID int64) ([]dataimport.ConfirmationBatch, error) {
	return w.csvChecks.ListConfirmationBatches(ctx, projectID)
}

func (w *Workbench) AddConfirmationCandidate(ctx context.Context, projectID, batchID int64, input dataimport.ConfirmationManual) error {
	return w.csvChecks.AddConfirmationCandidate(ctx, projectID, batchID, input)
}

func (w *Workbench) SetConfirmationDecision(ctx context.Context, projectID, batchID int64, ids []int64, allPending bool, decision, risk, reason string) error {
	return w.csvChecks.SetConfirmationDecision(ctx, projectID, batchID, ids, allPending, decision, risk, reason)
}

func (w *Workbench) LockConfirmationBatch(ctx context.Context, projectID, batchID int64) error {
	return w.csvChecks.LockConfirmationBatch(ctx, projectID, batchID)
}

func (w *Workbench) ListConfirmationCandidates(ctx context.Context, projectID, batchID int64, filter dataimport.ConfirmationFilter, offset int) (dataimport.ConfirmationPage, error) {
	return w.csvChecks.ListConfirmationCandidates(ctx, projectID, batchID, filter, offset)
}

func (w *Workbench) ReadConfirmationCoverage(ctx context.Context, projectID, batchID int64) (dataimport.ConfirmationCoverage, error) {
	return w.csvChecks.ReadConfirmationCoverage(ctx, projectID, batchID)
}

func (w *Workbench) ListConfirmationVerification(ctx context.Context, projectID, batchID int64, query, status string, offset int) (dataimport.ConfirmationVerificationPage, error) {
	return w.csvChecks.ListConfirmationVerification(ctx, projectID, batchID, query, status, offset)
}

func (w *Workbench) SaveConfirmationVerification(ctx context.Context, projectID, batchID, candidateID int64, expected string, fields dataimport.ConfirmationVerificationInput, approve bool) error {
	return w.csvChecks.SaveConfirmationVerification(ctx, projectID, batchID, candidateID, expected, fields, approve)
}

func (w *Workbench) CreateConfirmationLetters(ctx context.Context, projectID, batchID int64, candidateIDs []int64, template string) ([]int64, error) {
	return w.csvChecks.CreateConfirmationLetters(ctx, projectID, batchID, candidateIDs, template)
}

func (w *Workbench) ReissueConfirmationLetter(ctx context.Context, projectID, letterID int64, requestKey string) (int64, error) {
	return w.csvChecks.ReissueConfirmationLetter(ctx, projectID, letterID, requestKey)
}

func (w *Workbench) GetConfirmationLetter(ctx context.Context, projectID, id int64) (dataimport.ConfirmationLetter, error) {
	return w.csvChecks.GetConfirmationLetter(ctx, projectID, id)
}

func (w *Workbench) ListConfirmationLetters(ctx context.Context, projectID, batchID int64, offset int) (dataimport.ConfirmationLetterPage, error) {
	return w.csvChecks.ListConfirmationLetters(ctx, projectID, batchID, offset)
}

func (w *Workbench) ListConfirmationTracking(ctx context.Context, projectID, batchID, unitID int64, asOf string, dueOnly bool, offset int) (dataimport.ConfirmationTrackingPage, error) {
	return w.csvChecks.ListConfirmationTracking(ctx, projectID, batchID, unitID, asOf, dueOnly, offset)
}

func (w *Workbench) ListConfirmationTrackingEvents(ctx context.Context, projectID, letterID int64) ([]dataimport.ConfirmationTrackingEvent, error) {
	return w.csvChecks.ListConfirmationTrackingEvents(ctx, projectID, letterID)
}

func (w *Workbench) AddConfirmationTrackingEvent(ctx context.Context, projectID, letterID int64, input dataimport.ConfirmationTrackingInput) error {
	return w.csvChecks.AddConfirmationTrackingEvent(ctx, projectID, letterID, input)
}

func (w *Workbench) ListConfirmationDifferences(ctx context.Context, projectID, batchID int64, includeHistory bool, offset int) (dataimport.ConfirmationDifferencePage, error) {
	return w.csvChecks.ListConfirmationDifferences(ctx, projectID, batchID, includeHistory, offset)
}

func (w *Workbench) GetConfirmationDifference(ctx context.Context, projectID, matchID int64) (dataimport.ConfirmationDifferenceDetail, error) {
	return w.csvChecks.GetConfirmationDifference(ctx, projectID, matchID)
}

func (w *Workbench) AddConfirmationAdjustment(ctx context.Context, projectID, matchID int64, input dataimport.ConfirmationAdjustmentInput) error {
	return w.csvChecks.AddConfirmationAdjustment(ctx, projectID, matchID, input)
}

func (w *Workbench) VoidConfirmationAdjustment(ctx context.Context, projectID, matchID, adjustmentID int64, actor, reason string) error {
	return w.csvChecks.VoidConfirmationAdjustment(ctx, projectID, matchID, adjustmentID, actor, reason)
}

func (w *Workbench) DeleteConfirmationBatch(ctx context.Context, projectID, batchID int64) error {
	return w.csvChecks.DeleteConfirmationBatch(ctx, projectID, batchID)
}

func (w *Workbench) ListConfirmationAlternativeSources(ctx context.Context, projectID, batchID int64, offset int) (dataimport.ConfirmationAlternativeSourcePage, error) {
	return w.csvChecks.ListConfirmationAlternativeSources(ctx, projectID, batchID, offset)
}

func (w *Workbench) ListConfirmationAlternativeTasks(ctx context.Context, projectID, batchID int64, offset int) (dataimport.ConfirmationAlternativeTaskPage, error) {
	return w.csvChecks.ListConfirmationAlternativeTasks(ctx, projectID, batchID, offset)
}

func (w *Workbench) CreateConfirmationAlternative(ctx context.Context, projectID, batchID int64, input dataimport.ConfirmationAlternativeInput) (int64, error) {
	return w.csvChecks.CreateConfirmationAlternative(ctx, projectID, batchID, input)
}

func (w *Workbench) UpdateConfirmationAlternative(ctx context.Context, projectID, id int64, expected string, plan dataimport.ConfirmationAlternativePlan) error {
	return w.csvChecks.UpdateConfirmationAlternative(ctx, projectID, id, expected, plan)
}

func (w *Workbench) ListConfirmationAlternativeReviews(ctx context.Context, projectID, id int64) ([]dataimport.ConfirmationAlternativeReview, error) {
	return w.csvChecks.ListConfirmationAlternativeReviews(ctx, projectID, id)
}

func (w *Workbench) AddConfirmationAlternativeReview(ctx context.Context, projectID, id int64, expected, reviewer, conclusion, evidence string) error {
	return w.csvChecks.AddConfirmationAlternativeReview(ctx, projectID, id, expected, reviewer, conclusion, evidence)
}
