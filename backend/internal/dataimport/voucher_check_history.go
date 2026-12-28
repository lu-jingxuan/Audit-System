package dataimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

const voucherCheckHistorySchema = `
	CREATE TABLE IF NOT EXISTS audit_voucher_check_history (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		project_id INTEGER NOT NULL REFERENCES audit_projects(id) ON DELETE CASCADE,
		mapping_id INTEGER NOT NULL,
		unit_name TEXT NOT NULL,
		ledger_code TEXT NOT NULL,
		source_ref TEXT NOT NULL,
		file_name TEXT NOT NULL,
		checked_at TEXT NOT NULL,
		problem TEXT NOT NULL,
		report_json TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS audit_voucher_checks_project ON audit_voucher_check_history(project_id, id DESC);
`

const voucherCheckPageSize = 20

type VoucherCheckRecord struct {
	ID         int64  `json:"id"`
	UnitName   string `json:"unitName"`
	LedgerCode string `json:"ledgerCode"`
	SourceRef  string `json:"sourceRef"`
	FileName   string `json:"fileName"`
	CheckedAt  string `json:"checkedAt"`
	Problem    string `json:"problem"`
	Report     Report `json:"report"`
}

type VoucherCheckPage struct {
	Records []VoucherCheckRecord `json:"records"`
	HasMore bool                 `json:"hasMore"`
}

func (s *Store) CheckNamedVoucherFile(ctx context.Context, projectID, mappingID int64, name, extension, encoded string) (Report, error) {
	source, err := loadBatchSource(ctx, s.db, projectID, mappingID)
	if err != nil {
		return Report{}, err
	}
	report, checkErr := s.checkVoucherFile(ctx, source, extension, encoded)
	if ctx.Err() != nil {
		return Report{}, ctx.Err()
	}
	recorded := report
	recorded.ReviewKey = ""
	recorded.MappingID = mappingID
	if recorded.Issues == nil {
		recorded.Issues = make([]Issue, 0)
	}
	data, err := json.Marshal(recorded)
	if err != nil {
		return Report{}, err
	}
	var problem string
	if checkErr != nil {
		problem = checkErr.Error()
	}
	fileName := filepath.Base(strings.TrimSpace(name))
	if fileName == "." || fileName == "" {
		fileName = "凭证文件"
	}
	if _, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_voucher_check_history (
			project_id, mapping_id, unit_name, ledger_code, source_ref, file_name, checked_at, problem, report_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		projectID, mappingID, source.UnitName, source.LedgerCode, source.SourceRef, fileName,
		time.Now().UTC().Format(time.RFC3339Nano), problem, string(data)); err != nil {
		return Report{}, fmt.Errorf("保存凭证校验记录失败：%w", err)
	}
	return report, checkErr
}

func (s *Store) ListVoucherChecks(ctx context.Context, projectID int64, offset int) (VoucherCheckPage, error) {
	page := VoucherCheckPage{Records: make([]VoucherCheckRecord, 0, voucherCheckPageSize)}
	if projectID <= 0 || offset < 0 {
		return page, errors.New("项目或分页位置无效。")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, unit_name, ledger_code, source_ref, file_name, checked_at, problem, report_json
		FROM audit_voucher_check_history WHERE project_id = ? ORDER BY id DESC LIMIT ? OFFSET ?`,
		projectID, voucherCheckPageSize+1, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for rows.Next() {
		if len(page.Records) == voucherCheckPageSize {
			page.HasMore = true
			break
		}
		var record VoucherCheckRecord
		var encoded string
		if err := rows.Scan(&record.ID, &record.UnitName, &record.LedgerCode, &record.SourceRef,
			&record.FileName, &record.CheckedAt, &record.Problem, &encoded); err != nil {
			return VoucherCheckPage{}, err
		}
		if err := json.Unmarshal([]byte(encoded), &record.Report); err != nil {
			return VoucherCheckPage{}, fmt.Errorf("read voucher check report: %w", err)
		}
		page.Records = append(page.Records, record)
	}
	return page, rows.Err()
}
