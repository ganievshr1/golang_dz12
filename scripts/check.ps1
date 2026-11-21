param([switch]$Integration, [switch]$Race)

$ErrorActionPreference = 'Stop'
$projectRoot = Split-Path -Parent $PSScriptRoot
$testFlags = @('-count=1', '-cover')
$buildFlags = @()
if ($Race) {
    $testFlags += '-race'
    $buildFlags += '-race'
}

Push-Location $projectRoot

try {
    foreach ($module in @('ledger', 'gateway')) {
        Push-Location $module

        try {
            go test @testFlags ./...
            if ($LASTEXITCODE -ne 0) {
                throw "Tests failed: $module"
            }

            go vet ./...
            if ($LASTEXITCODE -ne 0) {
                throw "go vet failed: $module"
            }

            go build @buildFlags ./...
            if ($LASTEXITCODE -ne 0) {
                throw "Build failed: $module"
            }
        }
        finally {
            Pop-Location
        }
    }

    if ($Integration) {
        if (-not $env:TEST_DATABASE_URL) {
            throw 'Set TEST_DATABASE_URL first; see ledger/README.md.'
        }

        Push-Location ledger

        try {
            go test @testFlags -tags=integration -run 'Test(PostgresRedisIntegration|BulkPostgresIntegration)$' -v ./...

            if ($LASTEXITCODE -ne 0) {
                throw 'PostgreSQL + Redis integration test failed'
            }
        }
        finally {
            Pop-Location
        }
    }

    Write-Host '[OK] All selected checks passed.' -ForegroundColor Green
}
finally {
    Pop-Location
}