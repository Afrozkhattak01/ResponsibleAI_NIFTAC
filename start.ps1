# ResponsibleAI NIFTAC - One-click startup script
# Starts the backend (Docker), dashboard (Vite), and agent together.
# All data persists across restarts via Docker volumes and local cache files.
#
# Usage:  .\start.ps1
# Stop:   .\start.ps1 -Stop

param(
    [switch]$Stop
)

$ProjectRoot = $PSScriptRoot
$AgentDir    = Join-Path $ProjectRoot "agent"
$DashDir     = Join-Path $ProjectRoot "dashboard"
$AgentExe    = Join-Path $AgentDir "agent.exe"
$AgentConfig = Join-Path $AgentDir "testrun\agent.json"
$EnvFile     = Join-Path $ProjectRoot ".env"

# ---------------------------------------------------------------------------
# Stop mode
# ---------------------------------------------------------------------------
if ($Stop) {
    Write-Host "`n[*] Stopping all services..." -ForegroundColor Yellow

    # Stop agent
    $agentProc = Get-Process -Name "agent" -ErrorAction SilentlyContinue
    if ($agentProc) {
        Stop-Process -Name "agent" -Force
        Write-Host "    Agent stopped." -ForegroundColor Gray
    }

    # Stop the dashboard's Vite dev server only. Matching on the command line
    # leaves every other Node.js process on the machine alone.
    $viteProcs = Get-CimInstance Win32_Process -Filter "Name = 'node.exe'" -ErrorAction SilentlyContinue |
        Where-Object { $_.CommandLine -and $_.CommandLine -match "vite" }
    if ($viteProcs) {
        $viteProcs | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
        Write-Host "    Dashboard dev server stopped." -ForegroundColor Gray
    }

    # Stop Docker containers (keeps volumes intact)
    Set-Location $ProjectRoot
    docker compose stop 2>$null
    Write-Host "    Docker containers stopped (data preserved in volumes)." -ForegroundColor Gray
    Write-Host "`n[OK] All services stopped. Data is preserved for next run.`n" -ForegroundColor Green
    exit 0
}

# ---------------------------------------------------------------------------
# Startup
# ---------------------------------------------------------------------------
Write-Host ""
Write-Host "============================================" -ForegroundColor Cyan
Write-Host "  ResponsibleAI NIFTAC - System Startup" -ForegroundColor Cyan
Write-Host "============================================" -ForegroundColor Cyan
Write-Host ""

# 1. Check prerequisites
Write-Host "[1/5] Checking prerequisites..." -ForegroundColor Yellow

# Docker
$dockerOk = $false
try {
    docker ps 2>$null | Out-Null
    if ($LASTEXITCODE -eq 0) { $dockerOk = $true }
} catch {}
if (-not $dockerOk) {
    Write-Host "      Docker is not running. Starting Docker Desktop..." -ForegroundColor Gray
    # Docker Desktop installs machine-wide or per-user depending on the installer.
    $dockerExe = @(
        "$env:ProgramFiles\Docker\Docker\Docker Desktop.exe",
        "$env:LOCALAPPDATA\Programs\DockerDesktop\Docker Desktop.exe"
    ) | Where-Object { Test-Path $_ } | Select-Object -First 1
    if (-not $dockerExe) {
        Write-Host "      [ERROR] Docker Desktop not found. Install it or start it manually." -ForegroundColor Red
        exit 1
    }
    Start-Process $dockerExe
    Write-Host "      Waiting for Docker to be ready..." -ForegroundColor Gray
    $retries = 0
    while ($retries -lt 60) {
        Start-Sleep -Seconds 3
        try {
            docker ps 2>$null | Out-Null
            if ($LASTEXITCODE -eq 0) { $dockerOk = $true; break }
        } catch {}
        $retries++
    }
    if (-not $dockerOk) {
        Write-Host "      [ERROR] Docker failed to start after 3 minutes." -ForegroundColor Red
        exit 1
    }
}
Write-Host "      Docker: OK" -ForegroundColor Green

# Ollama
$ollamaOk = $false
try {
    $resp = Invoke-RestMethod -Uri "http://localhost:11434/api/tags" -ErrorAction Stop
    $ollamaOk = $true
} catch {}
if (-not $ollamaOk) {
    Write-Host "      Ollama: NOT RUNNING (discovery will not classify AI tools)" -ForegroundColor DarkYellow
    Write-Host "      Start Ollama and pull a model for full AI tool discovery." -ForegroundColor DarkYellow
} else {
    Write-Host "      Ollama: OK" -ForegroundColor Green
}

# .env file. The API refuses to start with the placeholder secrets from
# .env.example, so a new .env gets random ones.
function New-RandomSecret {
    $bytes = New-Object byte[] 36
    [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
    return ([Convert]::ToBase64String($bytes) -replace '[+/=]', '')
}
$placeholderPattern = '^(DB_PASSWORD|JWT_SECRET|ENROLLMENT_KEY)=(change-me|change-me-to-a-long-random-string)\s*$'
if (-not (Test-Path $EnvFile)) {
    Write-Host "      .env not found, creating it with random secrets..." -ForegroundColor Gray
    $lines = Get-Content (Join-Path $ProjectRoot ".env.example") | ForEach-Object {
        if ($_ -match $placeholderPattern) { "$($Matches[1])=$(New-RandomSecret)" } else { $_ }
    }
    Set-Content -Path $EnvFile -Value $lines -Encoding ascii
}
$stillPlaceholder = Get-Content $EnvFile | Where-Object { $_ -match $placeholderPattern }
if ($stillPlaceholder) {
    Write-Host "      [WARNING] .env still has placeholder values; the API will refuse to start. Replace them with long random strings:" -ForegroundColor DarkYellow
    $stillPlaceholder | ForEach-Object { Write-Host "        $(($_ -split '=')[0])" -ForegroundColor DarkYellow }
}
Write-Host "      .env: OK" -ForegroundColor Green

# 2. Start Docker containers (postgres + api)
Write-Host "`n[2/5] Starting backend (Docker)..." -ForegroundColor Yellow
Set-Location $ProjectRoot
docker compose up -d postgres api 2>&1 | Out-Null

# Wait for API to be healthy
$apiReady = $false
for ($i = 0; $i -lt 30; $i++) {
    try {
        $r = Invoke-WebRequest -Uri "http://localhost:8000/api/v1/endpoints" -UseBasicParsing -ErrorAction Stop
        if ($r.StatusCode -eq 401 -or $r.StatusCode -eq 200) { $apiReady = $true; break }
    } catch {
        if ($_.Exception.Response.StatusCode.value__ -eq 401) { $apiReady = $true; break }
    }
    Start-Sleep -Seconds 2
}
if ($apiReady) {
    Write-Host "      Backend API: OK (http://localhost:8000)" -ForegroundColor Green
} else {
    Write-Host "      [WARNING] Backend API may not be ready yet." -ForegroundColor DarkYellow
}

# 3. Make sure the initial admin account exists. seed_dev.py only creates it
# when missing, so running it every time is safe. (A login probe can't tell
# "no account yet" from "password already changed": both return 401.)
Write-Host "`n[3/5] Checking database..." -ForegroundColor Yellow
$seedOutput = docker compose exec -T api python seed_dev.py 2>&1
if ($LASTEXITCODE -eq 0) {
    if ($seedOutput -match "Created") {
        Write-Host "      Created initial admin account: admin / admin123 (change it at first login)" -ForegroundColor Green
    } else {
        Write-Host "      Admin account exists: OK" -ForegroundColor Green
    }
} else {
    Write-Host "      [WARNING] Could not check the admin account: $seedOutput" -ForegroundColor DarkYellow
}

# 4. Start the agent
Write-Host "`n[4/5] Starting endpoint agent..." -ForegroundColor Yellow

# Build the agent if it's missing, or rebuild it when any Go source is newer
# than the binary (otherwise code changes never reach the running agent).
$goAvailable = [bool](Get-Command go -ErrorAction SilentlyContinue)
$needsBuild = -not (Test-Path $AgentExe)
if (-not $needsBuild) {
    $exeTime = (Get-Item $AgentExe).LastWriteTime
    $newerSource = Get-ChildItem -Path $AgentDir -Recurse -Include *.go, go.mod, go.sum |
        Where-Object { $_.LastWriteTime -gt $exeTime } | Select-Object -First 1
    $needsBuild = [bool]$newerSource
}
if ($needsBuild) {
    if ($goAvailable) {
        Write-Host "      Building agent..." -ForegroundColor Gray
        Set-Location $AgentDir
        go build -o agent.exe . 2>&1 | Out-Null
        Set-Location $ProjectRoot
    } elseif (Test-Path $AgentExe) {
        Write-Host "      [WARNING] Agent sources changed but Go isn't installed; running the existing agent.exe" -ForegroundColor DarkYellow
    } else {
        Write-Host "      [ERROR] agent.exe is missing and Go isn't installed to build it." -ForegroundColor Red
        exit 1
    }
}

# Check if agent is already running
$existingAgent = Get-Process -Name "agent" -ErrorAction SilentlyContinue
if ($existingAgent) {
    Write-Host "      Agent already running (PID $($existingAgent.Id))" -ForegroundColor Green
} else {
    # Determine Ollama model
    $ollamaModel = "qwen3:8b"
    if ($ollamaOk) {
        try {
            $models = (Invoke-RestMethod -Uri "http://localhost:11434/api/tags").models
            $preferred = @("qwen3:8b", "hermes3:latest", "llama3.2:3b", "qwen3:14b")
            foreach ($m in $preferred) {
                if ($models.name -contains $m) { $ollamaModel = $m; break }
            }
        } catch {}
    }

    $env:AGENT_SERVER_URL = "http://localhost:8000"

    # Read enrollment key from .env
    $envContent = Get-Content $EnvFile
    $enrollKey = ($envContent | Where-Object { $_ -match "^ENROLLMENT_KEY=" }) -replace "^ENROLLMENT_KEY=", ""
    $env:AGENT_ENROLLMENT_KEY = $enrollKey
    $env:AGENT_PC_NAME = $env:COMPUTERNAME

    # Create testrun dir if needed
    $testrunDir = Join-Path $AgentDir "testrun"
    if (-not (Test-Path $testrunDir)) {
        New-Item -ItemType Directory -Path $testrunDir -Force | Out-Null
    }

    $agentArgs = @(
        "-config", $AgentConfig,
        "-ollama-model", $ollamaModel,
        "-interval", "2m"
    )

    Start-Process -FilePath $AgentExe -ArgumentList $agentArgs -NoNewWindow
    Start-Sleep -Seconds 2
    $newAgent = Get-Process -Name "agent" -ErrorAction SilentlyContinue
    if ($newAgent) {
        Write-Host "      Agent started (PID $($newAgent.Id), model=$ollamaModel)" -ForegroundColor Green

        # Show enrollment status
        if (Test-Path $AgentConfig) {
            $cfg = Get-Content $AgentConfig | ConvertFrom-Json
            Write-Host "      Endpoint ID: $($cfg.endpoint_id)" -ForegroundColor Gray
            Write-Host "      Capture token: $($cfg.local_capture_token)" -ForegroundColor Gray
        }
    } else {
        Write-Host "      [WARNING] Agent may not have started." -ForegroundColor DarkYellow
    }
}

# 5. Start dashboard dev server
Write-Host "`n[5/5] Starting dashboard..." -ForegroundColor Yellow
Set-Location $DashDir

# Check if node_modules exist
if (-not (Test-Path (Join-Path $DashDir "node_modules"))) {
    Write-Host "      Installing dashboard dependencies..." -ForegroundColor Gray
    npm install 2>&1 | Out-Null
}

# Check if dashboard is already running on port 5173
$dashRunning = $false
try {
    $r = Invoke-WebRequest -Uri "http://localhost:5173" -UseBasicParsing -ErrorAction Stop
    $dashRunning = $true
} catch {}

if ($dashRunning) {
    Write-Host "      Dashboard already running: OK" -ForegroundColor Green
} else {
    # npx is a .cmd shim on Windows; Start-Process can't launch the bare name.
    Start-Process -FilePath "npx.cmd" -ArgumentList "vite", "--host" -NoNewWindow -WorkingDirectory $DashDir
    Start-Sleep -Seconds 4
    Write-Host "      Dashboard started: OK" -ForegroundColor Green
}

# ---------------------------------------------------------------------------
# Summary
# ---------------------------------------------------------------------------
Set-Location $ProjectRoot
Write-Host ""
Write-Host "============================================" -ForegroundColor Cyan
Write-Host "  All services running!" -ForegroundColor Green
Write-Host "============================================" -ForegroundColor Cyan
Write-Host ""
Write-Host "  Dashboard:    http://localhost:5173" -ForegroundColor White
Write-Host "  Backend API:  http://localhost:8000" -ForegroundColor White
Write-Host "  Agent:        Running on $env:COMPUTERNAME" -ForegroundColor White
Write-Host ""
Write-Host "  Data persistence:" -ForegroundColor White
Write-Host "    Database:         Docker volume 'responsibleai_niftac_pgdata'" -ForegroundColor Gray
Write-Host "    Agent config:     agent\testrun\agent.json" -ForegroundColor Gray
Write-Host "    Discovery cache:  agent\testrun\classification_cache.json" -ForegroundColor Gray
Write-Host "    Gazetteer cache:  agent\testrun\gazetteer_cache.json" -ForegroundColor Gray
Write-Host "    Event queue:      agent\testrun\outbox.db" -ForegroundColor Gray
Write-Host ""
Write-Host "  Stop all:  .\start.ps1 -Stop" -ForegroundColor DarkYellow
Write-Host "  Note: 'docker compose down' preserves data." -ForegroundColor Gray
Write-Host "        'docker compose down -v' DESTROYS data." -ForegroundColor Red
Write-Host ""
