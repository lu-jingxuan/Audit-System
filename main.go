package main

import (
	"context"
	"flag"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"audit-system/backend/app"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func main() {
	check := flag.Bool("check", false, "verify the local SQLite connection and exit")
	flag.Parse()

	if err := run(*check); err != nil {
		log.Fatal(err)
	}
}

func run(check bool) error {
	dataSource := ":memory:"
	if !check {
		var err error
		dataSource, err = localProjectDatabase()
		if err != nil {
			return err
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	workbench, closeDatabase, err := app.OpenWorkbench(ctx, dataSource)
	cancel()
	if err != nil {
		return err
	}
	defer closeDatabase()

	if check {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := workbench.Health(ctx)
		return err
	}

	desktop := application.New(application.Options{
		Name: "Audit System",
		Services: []application.Service{
			application.NewService(workbench),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(frontendAssets()),
		},
	})

	desktop.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "集团审计工作台",
		Width:            1280,
		Height:           880,
		MinWidth:         880,
		MinHeight:        580,
		Frameless:        true,
		BackgroundColour: application.NewRGB(247, 248, 250),
		URL:              "/",
	})

	return desktop.Run()
}

func localProjectDatabase() (string, error) {
	var root string
	if runtime.GOOS == "windows" {
		root = os.Getenv("LOCALAPPDATA")
	}
	if root == "" {
		var err error
		root, err = os.UserConfigDir()
		if err != nil {
			return "", err
		}
	}

	dir := filepath.Join(root, "Audit System")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, "projects.sqlite3"), nil
}
