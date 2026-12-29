package dataimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

type SampleEvidence struct {
	Kind      string `json:"kind"`
	Reference string `json:"reference"`
	Missing   bool   `json:"missing"`
}

type SampleInspection struct {
	FileLines  []int            `json:"fileLines"`
	Steps      string           `json:"steps"`
	Examiner   string           `json:"examiner"`
	Date       string           `json:"date"`
	Conclusion string           `json:"conclusion"`
	Difference string           `json:"difference"`
	FollowUp   string           `json:"followUp"`
	Evidence   []SampleEvidence `json:"evidence"`
	Status     string           `json:"status"`
	UpdatedAt  string           `json:"updatedAt"`
}

func (s *Store) SaveSampleInspection(ctx context.Context, projectID, runID, sampleID int64, inspection SampleInspection) (SampleInspection, error) {
	if err := inspection.normalize(); err != nil {
		return SampleInspection{}, err
	}
	var payload string
	err := s.db.QueryRowContext(ctx, `
		SELECT i.candidate_json FROM audit_large_samples i
		JOIN audit_large_sample_runs r ON r.id = i.run_id
		WHERE r.project_id = ? AND r.id = ? AND i.id = ?`, projectID, runID, sampleID).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return SampleInspection{}, errors.New("当前项目中找不到该样本。")
	}
	if err != nil {
		return SampleInspection{}, err
	}
	var sample LargeVoucherSample
	if err := json.Unmarshal([]byte(payload), &sample); err != nil {
		return SampleInspection{}, err
	}
	if len(sample.Hits) == 0 {
		return SampleInspection{}, errors.New("该样本缺少凭证定位信息。")
	}
	voucher, err := s.GetVoucherDetail(ctx, projectID, sample.BatchID, sample.Hits[0].FileLine)
	if err != nil {
		return SampleInspection{}, err
	}
	permittedLines := make(map[int]bool, len(voucher.Lines))
	for _, line := range voucher.Lines {
		permittedLines[line.FileLine] = true
	}
	for _, line := range inspection.FileLines {
		if !permittedLines[line] {
			return SampleInspection{}, errors.New("关联分录必须属于样本的整张凭证。")
		}
	}

	previous := inspection.UpdatedAt
	inspection.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	data, err := json.Marshal(inspection)
	if err != nil {
		return SampleInspection{}, err
	}
	var savedID int64
	err = s.db.QueryRowContext(ctx, `
		INSERT INTO audit_sample_inspections (sample_id, payload, updated_at)
		SELECT i.id, ?, ? FROM audit_large_samples i JOIN audit_large_sample_runs r ON r.id = i.run_id
		WHERE r.project_id = ? AND r.id = ? AND i.id = ?
		  AND (? = '' OR EXISTS (SELECT 1 FROM audit_sample_inspections WHERE sample_id = i.id))
		ON CONFLICT(sample_id) DO UPDATE SET payload = excluded.payload, updated_at = excluded.updated_at
		WHERE audit_sample_inspections.updated_at = ?
		RETURNING sample_id`, string(data), inspection.UpdatedAt, projectID, runID, sampleID, previous, previous).Scan(&savedID)
	if errors.Is(err, sql.ErrNoRows) {
		return SampleInspection{}, errors.New("检查记录已变化，请刷新清单后重试。")
	}
	if err != nil {
		return SampleInspection{}, err
	}
	return inspection, nil
}

func (r *SampleInspection) normalize() error {
	r.Steps = strings.TrimSpace(r.Steps)
	r.Examiner = strings.TrimSpace(r.Examiner)
	r.Difference = strings.TrimSpace(r.Difference)
	r.FollowUp = strings.TrimSpace(r.FollowUp)
	if r.Steps == "" || r.Examiner == "" || len(r.FileLines) == 0 {
		return errors.New("请选择关联分录，并填写检查步骤与执行人。")
	}
	if _, err := time.Parse(time.DateOnly, r.Date); err != nil {
		return errors.New("请输入有效的检查日期。")
	}
	switch r.Conclusion {
	case "未见差异", "存在差异", "待确认":
	default:
		return errors.New("请选择检查结论。")
	}
	if r.Conclusion == "存在差异" && r.Difference == "" {
		return errors.New("结论存在差异时，请填写差异说明。")
	}
	if len(r.Evidence) > 50 {
		return errors.New("每个样本最多登记 50 条证据。")
	}
	r.Status = "已查"
	if len(r.Evidence) == 0 {
		r.Status = "待补件"
		r.Evidence = []SampleEvidence{}
	}
	for i := range r.Evidence {
		item := &r.Evidence[i]
		switch item.Kind {
		case "合同", "发票", "回单", "其他":
		default:
			return errors.New("请选择有效的证据类型。")
		}
		item.Reference = strings.TrimSpace(item.Reference)
		item.Missing = item.Missing || item.Reference == ""
		if item.Missing {
			r.Status = "待补件"
		}
	}
	slices.Sort(r.FileLines)
	r.FileLines = slices.Compact(r.FileLines)
	if r.Status == "已查" && r.Conclusion == "存在差异" {
		r.Status = "有差异"
	}
	if r.Status == "已查" && r.Conclusion == "待确认" {
		r.Status = "待确认"
	}
	return nil
}
