# Runs the backend test suite against a fresh, disposable PostgreSQL (testing.md).
# Windows counterpart of scripts/test-backend.sh.
#
# The database lives in its own Compose project and is removed again afterwards. Its password is
# generated per run and exists only in this process's environment - it is never printed or saved.
$ErrorActionPreference = 'Stop'

$rootDir = Split-Path -Parent $PSScriptRoot
$composeArgs = @('compose', '-p', 'chartwerk-test',
    '-f', (Join-Path $rootDir 'docker-compose.yaml'),
    '-f', (Join-Path $rootDir 'docker-compose.test.yaml'))

$env:DB_NAME = 'chartwerk_test'
$env:DB_USER = 'chartwerk_test'
$env:DB_PASSWORD = [System.Security.Cryptography.RandomNumberGenerator]::GetHexString(48, $true)

function Remove-TestDatabase {
    docker @composeArgs down -v --remove-orphans 2>&1 | Out-Null
}

try {
    Remove-TestDatabase
    docker @composeArgs up -d --wait --wait-timeout 90 chartwerk-db
    if ($LASTEXITCODE -ne 0) { throw 'The test database did not become healthy.' }

    $env:DB_HOST = '127.0.0.1'
    $env:DB_PORT = '55442'
    $env:DB_SSLMODE = 'disable'
    Push-Location (Join-Path $rootDir 'backend')
    try {
        go test @args ./...
        if ($LASTEXITCODE -ne 0) { throw 'Backend tests failed.' }
    }
    finally {
        Pop-Location
    }
}
finally {
    Remove-TestDatabase
    Remove-Item Env:DB_PASSWORD -ErrorAction SilentlyContinue
}
