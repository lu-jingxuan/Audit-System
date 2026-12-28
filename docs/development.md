# 本地开发

本项目使用 Go 1.26、Wails v3.2.0、Vue 3 和 Vite 8。Go 模块固定 Wails CLI 版本并指定 Go 1.26.10 工具链。Windows 桌面预览使用系统的 WebView2，SQLite 驱动在 Windows 构建时无需 CGo。

从项目根目录安装锁定依赖和检查工具链。

```powershell
npm --prefix frontend ci
go mod download
go tool wails3 doctor
```

## 开发与构建

- 桌面开发使用 `go tool wails3 dev`。它启动 Vite，生成绑定，并在 Go 文件变动后重建桌面进程。默认开发端口是 9245。
- 单独预览界面使用 `npm --prefix frontend run dev`，默认端口是 5173。
- 修改 Go 服务后，可以用 `go tool wails3 generate bindings -ts -d frontend/bindings` 单独更新 TypeScript 绑定。
- 用 `go run . -check` 检查 SQLite 驱动是否能执行查询。
- 用 `./build/windows/build.ps1` 构建 Windows 可执行文件。产物是 `bin/AuditSystem.exe`。

桌面启动后会读取本机项目列表，新建项目保存在 Windows 的 `%LOCALAPPDATA%\Audit System\projects.sqlite3`。华远集团示例项目使用独立的前端示例数据。设置窗口显示 Go 后端连接状态和 SQLite 版本，`go run . -check` 仍使用内存数据库进行连通检查。

