package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func (w *Workbench) ExportSampleWorkpapers(ctx context.Context, projectID int64, runIDs []int64) (int, error) {
	if len(runIDs) == 0 {
		return 0, errors.New("请选择至少一份已保存清单。")
	}
	return saveWorkbook(ctx, "抽凭底稿.xlsx", func(output io.Writer) (int, error) {
		return w.csvChecks.WriteSampleWorkpapers(ctx, projectID, runIDs, output)
	})
}

func (w *Workbench) ExportOpeningCarryover(ctx context.Context, projectID, id int64, category string) (int, error) {
	if category != "指定匹配" && category != "FIFO估算" {
		return 0, errors.New("请选择导出指定匹配或 FIFO 估算。")
	}
	return saveWorkbook(ctx, "期初衔接-"+category+".xlsx", func(output io.Writer) (int, error) {
		return w.csvChecks.WriteOpeningCarryover(ctx, projectID, id, category, output)
	})
}

func (w *Workbench) ExportConfirmationLetter(ctx context.Context, projectID, id int64) (int, error) {
	letter, err := w.csvChecks.GetConfirmationLetter(ctx, projectID, id)
	if err != nil {
		return 0, err
	}
	return saveAuditFile(ctx, letter.Number+".docx", "Word 文档", ".docx", func(output io.Writer) (int, error) {
		return w.csvChecks.WriteConfirmationLetterDocx(ctx, projectID, id, output)
	})
}

func saveWorkbook(ctx context.Context, fileName string, write func(io.Writer) (int, error)) (int, error) {
	return saveAuditFile(ctx, fileName, "Excel 工作簿", ".xlsx", write)
}

func saveAuditFile(ctx context.Context, fileName, fileType, extension string, write func(io.Writer) (int, error)) (int, error) {
	desktop := application.Get()
	if desktop == nil {
		return 0, fmt.Errorf("请在桌面版中保存%s。", fileType)
	}
	dialog := desktop.Dialog.SaveFile().
		SetFilename(fileName).
		AddFilter(fileType, "*"+extension)
	if window := desktop.Window.Current(); window != nil {
		dialog.AttachToWindow(window)
	}
	path, err := dialog.PromptForSingleSelection()
	if err != nil {
		if err.Error() == "cancelled by user" {
			return 0, nil
		}
		return 0, fmt.Errorf("无法打开保存窗口：%w", err)
	}
	if path == "" {
		return 0, nil
	}
	if !strings.EqualFold(filepath.Ext(path), extension) {
		return 0, fmt.Errorf("请使用 %s 扩展名保存。", extension)
	}
	staged, err := os.CreateTemp(filepath.Dir(path), ".audit-export-*"+extension)
	if err != nil {
		return 0, fmt.Errorf("无法在所选位置创建底稿：%w", err)
	}
	defer os.Remove(staged.Name())
	count, err := write(staged)
	closeErr := staged.Close()
	if err != nil {
		return 0, err
	}
	if closeErr != nil {
		return 0, fmt.Errorf("无法写入底稿：%w", closeErr)
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := os.Rename(staged.Name(), path); err != nil {
		return 0, fmt.Errorf("无法保存底稿，请检查文件是否已打开：%w", err)
	}
	return count, nil
}

func (w *Workbench) ExportConfirmationDifference(ctx context.Context, projectID, matchID int64) (int, error) {
	detail, err := w.csvChecks.GetConfirmationDifference(ctx, projectID, matchID)
	if err != nil {
		return 0, err
	}
	name := fmt.Sprintf("%s-差异调节-%d.xlsx", detail.Summary.Number, matchID)
	return saveWorkbook(ctx, name, func(output io.Writer) (int, error) {
		return w.csvChecks.WriteConfirmationDifference(ctx, projectID, matchID, output)
	})
}
