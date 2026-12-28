$ErrorActionPreference = 'Stop'

Push-Location (Join-Path $PSScriptRoot '../..')
try {
    go tool wails3 generate bindings -ts -d frontend/bindings
    if ($LASTEXITCODE -ne 0) { throw 'Wails binding generation failed.' }

    npm --prefix frontend run build
    if ($LASTEXITCODE -ne 0) { throw 'Frontend build failed.' }

    go build -tags production -trimpath -ldflags '-H=windowsgui' -o bin/AuditSystem.exe .
    if ($LASTEXITCODE -ne 0) { throw 'Desktop build failed.' }
} finally {
    Pop-Location
}

