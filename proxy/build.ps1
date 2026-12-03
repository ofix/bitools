<#
.SYNOPSIS
交叉编译脚本
--os 支持简写 linux / mac / windows
不传 -Os 编译全部平台；不传 -Role 编译 server + client
#>
param(
    [string]$Os = "",
    [string]$Role = "",
    [string]$OutputDir = "./bin",
    [switch]$NoFips,
    [switch]$BuildTest
)
$ErrorActionPreference = "Stop"

$ALL_PLATFORMS = @("linux-arm64","darwin-arm64","windows-amd64")
$ALL_ROLES = @("server","client")

# 简写别名映射
$aliasMap = @{
    "linux"   = "linux-arm64"
    "mac"     = "darwin-arm64"
    "windows" = "windows-amd64"
}
$platMap = @{
    "linux-arm64"    = @{ GOOS="linux"; GOARCH="arm64" }
    "darwin-arm64"   = @{ GOOS="darwin"; GOARCH="arm64" }
    "windows-amd64"  = @{ GOOS="windows"; GOARCH="amd64" }
}

# 解析平台
if ([string]::IsNullOrWhiteSpace($Os)) {
    $buildPlats = $ALL_PLATFORMS
} else {
    $realPlat = $Os
    if ($aliasMap.ContainsKey($Os)) {
        $realPlat = $aliasMap[$Os]
    }
    if (-not $platMap.ContainsKey($realPlat)) {
        Write-Error "❌ 非法平台 '$Os'，可选简写：linux mac windows"
        exit 1
    }
    $buildPlats = @($realPlat)
}

# 解析角色
if ([string]::IsNullOrWhiteSpace($Role)) {
    $buildRoles = $ALL_ROLES
} else {
    if ($Role -notin @("server","client")) {
        Write-Error "❌ Role 只能是 server / client"
        exit 1
    }
    $buildRoles = @($Role)
}

if (-not (Test-Path $OutputDir)) {
    New-Item -ItemType Directory -Force $OutputDir | Out-Null
}

function Build-One {
    param(
        $srcPath,
        $outFile,
        $goos,
        $goarch
    )
    Write-Host "`n========================================" -ForegroundColor Cyan
    Write-Host "GOOS=$goos GOARCH=$goarch"
    Write-Host "SRC: $srcPath"
    Write-Host "OUT: $outFile"

    $env:CGO_ENABLED = "0"
    $env:GOOS = $goos
    $env:GOARCH = $goarch
    if ($NoFips) {
        Remove-Item Env:GOFIPS140 -ErrorAction SilentlyContinue
    } else {
        $env:GOFIPS140 = "latest"
    }
    go build -ldflags="-s -w" -o $outFile $srcPath
    Write-Host "✅ OK: $outFile" -ForegroundColor Green
}

foreach ($plat in $buildPlats) {
    $cfg = $platMap[$plat]
    $gos = $cfg.GOOS
    $garch = $cfg.GOARCH

    foreach ($r in $buildRoles) {
        if ($r -eq "server" -and $gos -eq "windows") {
            Write-Host "⏭ 跳过：windows 不支持 server" -ForegroundColor Yellow
            continue
        }
        if ($r -eq "server") {
            $src = "./cmd/server"
            $binName = "proxy.server"
        } else {
            $src = "./cmd/client"
            if ($gos -eq "windows") {
                $binName = "httpd.exe"
            } else {
                $binName = "httpd"
            }
        }
        $outPath = Join-Path $OutputDir $binName
        Build-One -srcPath $src -outFile $outPath -goos $gos -goarch $garch
    }
}

if ($BuildTest) {
    Write-Host "`n👉 编译 test (darwin-arm64)" -ForegroundColor Yellow
    $testOut = Join-Path $OutputDir "test"
    Build-One -srcPath "./cmd/test" -outFile $testOut -goos "darwin" -goarch "arm64"
}

Write-Host "`n🎉 编译结束，输出目录：$OutputDir" -ForegroundColor Green
Get-ChildItem $OutputDir
