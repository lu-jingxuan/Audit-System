package dataimport

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type Store struct {
	db *sql.DB
}

type batchSource struct {
	ProjectID, MappingID, UnitID        int64
	UnitName, LedgerCode, Basis, Layer  string
	SourceKind, SourceRef, SourceLedger string
	Rule                                Rule
}

func Open(ctx context.Context, db *sql.DB) (*Store, error) {
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS audit_csv_checks (
			project_id INTEGER NOT NULL REFERENCES audit_projects(id) ON DELETE CASCADE,
			file_hash BLOB NOT NULL,
			PRIMARY KEY (project_id, file_hash)
		)`); err != nil {
		return nil, fmt.Errorf("prepare CSV check history: %w", err)
	}
	if _, err := db.ExecContext(ctx, batchSchema); err != nil {
		return nil, fmt.Errorf("prepare voucher batches: %w", err)
	}
	if _, err := db.ExecContext(ctx, voucherCheckHistorySchema); err != nil {
		return nil, fmt.Errorf("prepare voucher check history: %w", err)
	}
	if _, err := db.ExecContext(ctx, balanceSchema); err != nil {
		return nil, fmt.Errorf("prepare balance batches: %w", err)
	}
	if _, err := db.ExecContext(ctx, counterpartySchema); err != nil {
		return nil, fmt.Errorf("prepare counterparty details: %w", err)
	}
	if _, err := db.ExecContext(ctx, openingCarryoverSchema); err != nil {
		return nil, fmt.Errorf("prepare opening carryover register: %w", err)
	}
	if _, err := db.ExecContext(ctx, settlementSchema); err != nil {
		return nil, fmt.Errorf("prepare settlement register: %w", err)
	}
	if _, err := db.ExecContext(ctx, confirmationSchema); err != nil {
		return nil, fmt.Errorf("prepare confirmation selections: %w", err)
	}
	if _, err := db.ExecContext(ctx, confirmationVerificationSchema); err != nil {
		return nil, fmt.Errorf("prepare confirmation verification: %w", err)
	}
	if _, err := db.ExecContext(ctx, confirmationLettersSchema); err != nil {
		return nil, fmt.Errorf("prepare confirmation letter drafts: %w", err)
	}
	if _, err := db.ExecContext(ctx, confirmationTrackingSchema); err != nil {
		return nil, fmt.Errorf("prepare confirmation tracking: %w", err)
	}
	if _, err := db.ExecContext(ctx, confirmationDifferenceSchema); err != nil {
		return nil, fmt.Errorf("prepare confirmation difference adjustments: %w", err)
	}
	if _, err := db.ExecContext(ctx, confirmationAlternativeSchema); err != nil {
		return nil, fmt.Errorf("prepare confirmation alternative tasks: %w", err)
	}
	if _, err := db.ExecContext(ctx, agingSchema); err != nil {
		return nil, fmt.Errorf("prepare aging reports: %w", err)
	}
	if _, err := db.ExecContext(ctx, samplingSchema); err != nil {
		return nil, fmt.Errorf("prepare large voucher samples: %w", err)
	}
	if _, err := db.ExecContext(ctx, randomSampleSchema); err != nil {
		return nil, fmt.Errorf("prepare random samples: %w", err)
	}
	return &Store{db: db}, nil
}

func loadBatchSource(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, projectID, mappingID int64) (batchSource, error) {
	source := batchSource{ProjectID: projectID, MappingID: mappingID}
	err := q.QueryRowContext(ctx, `
		SELECT m.unit_id, u.name, m.ledger_code, m.accounting_basis, m.book_layer,
			m.source_kind, m.source_ref, m.source_ledger, m.source_org, m.effective_from, m.effective_to
		FROM audit_ledger_mappings m
		JOIN audit_organization_units u ON u.project_id = m.project_id AND u.id = m.unit_id
		WHERE m.project_id = ? AND m.id = ? AND m.source_role = '主来源'`,
		projectID, mappingID).Scan(&source.UnitID, &source.UnitName, &source.LedgerCode, &source.Basis, &source.Layer,
		&source.SourceKind, &source.SourceRef, &source.SourceLedger, &source.Rule.SourceOrganization,
		&source.Rule.EffectiveFrom, &source.Rule.EffectiveTo)
	if errors.Is(err, sql.ErrNoRows) {
		return source, errors.New("请选择当前项目的主来源映射。")
	}
	return source, err
}

func (s batchSource) reviewKey(extension string, fingerprint [sha256.Size]byte) string {
	facts, _ := json.Marshal(s)
	digest := sha256.New()
	digest.Write(facts)
	digest.Write([]byte(strings.ToLower(extension)))
	digest.Write(fingerprint[:])
	return hex.EncodeToString(digest.Sum(nil))
}

func decodeVoucherFile(encoded string) ([]byte, error) {
	if len(encoded) > base64.StdEncoding.EncodedLen(MaxCSVSize) {
		return nil, errors.New("文件不能超过 10 MB。")
	}
	data, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, errors.New("不能读取文件内容，请重新选取文件。")
	}
	return data, nil
}

func parseVoucherFile(ctx context.Context, extension string, data []byte, rule Rule, sink func(VoucherLine)) (Report, error) {
	switch strings.ToLower(extension) {
	case ".csv":
		return checkCSV(ctx, data, rule, sink)
	case ".xlsx":
		return checkXLSX(ctx, data, rule, sink)
	default:
		return Report{}, errors.New("请选择 CSV 或 XLSX 文件。")
	}
}

func (s *Store) Check(ctx context.Context, projectID, mappingID int64, encoded string) (Report, error) {
	return s.CheckFile(ctx, projectID, mappingID, ".csv", encoded)
}

func (s *Store) CheckFile(ctx context.Context, projectID, mappingID int64, extension, encoded string) (Report, error) {
	source, err := loadBatchSource(ctx, s.db, projectID, mappingID)
	if err != nil {
		return Report{}, err
	}
	return s.checkVoucherFile(ctx, source, extension, encoded)
}

func (s *Store) checkVoucherFile(ctx context.Context, source batchSource, extension, encoded string) (Report, error) {
	data, err := decodeVoucherFile(encoded)
	if err != nil {
		return Report{}, err
	}
	report, err := parseVoucherFile(ctx, extension, data, source.Rule, nil)
	if err != nil {
		return report, err
	}

	fingerprint := sha256.Sum256(data)
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_csv_checks (project_id, file_hash) VALUES (?, ?)
		ON CONFLICT (project_id, file_hash) DO NOTHING`, source.ProjectID, fingerprint[:])
	if err != nil {
		return Report{}, fmt.Errorf("record file check fingerprint: %w", err)
	}
	inserted, err := result.RowsAffected()
	if err != nil {
		return Report{}, err
	}
	report.DuplicateFile = inserted == 0
	report.MappingID = source.MappingID
	report.ReviewKey = source.reviewKey(extension, fingerprint)
	err = s.db.QueryRowContext(ctx, `
		SELECT id FROM audit_voucher_batches WHERE project_id = ? AND file_hash = ?`,
		source.ProjectID, fingerprint[:]).Scan(&report.ExistingBatchID)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return report, err
}
