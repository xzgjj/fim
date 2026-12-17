# FIM 本机/WSL 环境自检（E0）
# 用法: pwsh -File scripts/env_check.ps1 [-OutFile deploy/bench/env-selfcheck.md]
param(
    [string]$OutFile = "deploy/bench/env-selfcheck.md",
    [string]$Distro = "Ubuntu-26.04"
)

$ErrorActionPreference = "Continue"
$RepoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
$lines = New-Object System.Collections.Generic.List[string]

function Add-Line([string]$text = "") { $lines.Add($text) }
function Invoke-Capture([string]$exe, [string[]]$arguments) {
    try {
        $out = & $exe @arguments 2>&1 | Out-String
        return $out.Trim()
    } catch {
        return "UNAVAILABLE: $($_.Exception.Message)"
    }
}

Add-Line "# FIM 环境自检记录（E0）"
Add-Line ""
Add-Line "生成时间（本机）：$(Get-Date -Format 'yyyy-MM-dd HH:mm:ss zzz')"
Add-Line "仓库路径：``$RepoRoot``"
Add-Line ""

Add-Line "## 1. Windows 宿主"
Add-Line ""
Add-Line "| 项 | 实测值 |"
Add-Line "| --- | --- |"
$os = Get-CimInstance Win32_OperatingSystem -ErrorAction SilentlyContinue
if ($os) {
    $totalGiB = [math]::Round($os.TotalVisibleMemorySize / 1MB, 1)
    $freeGiB = [math]::Round($os.FreePhysicalMemory / 1MB, 1)
    Add-Line "| 操作系统 | $($os.Caption) $($os.Version) |"
    Add-Line "| 物理内存 | 总计 ${totalGiB} GiB，可用 ${freeGiB} GiB |"
}
$cpu = Get-CimInstance Win32_Processor -ErrorAction SilentlyContinue | Select-Object -First 1
if ($cpu) { Add-Line "| CPU | $($cpu.Name), $($cpu.NumberOfLogicalProcessors) 逻辑核 |" }
Add-Line "| Go（PATH） | $(Invoke-Capture go @('version')) |"
Add-Line "| Python（PATH） | $(Invoke-Capture python @('--version')) |"
$wslConfig = Join-Path $env:USERPROFILE ".wslconfig"
if (Test-Path $wslConfig) {
    Add-Line "| .wslconfig | 存在 |"
    Add-Line ""
    Add-Line '```ini'
    Get-Content $wslConfig | ForEach-Object { Add-Line $_ }
    Add-Line '```'
} else {
    Add-Line "| .wslconfig | 未配置（使用 WSL 默认资源限制） |"
}
Add-Line ""

Add-Line "## 2. WSL2 发行版"
Add-Line ""
Add-Line '```text'
Invoke-Capture wsl.exe @('--list', '--verbose') -split "`r?`n" | ForEach-Object { if ($_.Trim()) { Add-Line $_ } }
Add-Line '```'
Add-Line ""

Add-Line "## 3. WSL 内部（$Distro）"
Add-Line ""
$probeScript = @'
echo "OS: $(. /etc/os-release && echo "$PRETTY_NAME")"
echo "Kernel: $(uname -r)"
echo "CPU: $(nproc) logical cores"
echo "Memory: $(free -m | awk '/^Mem:/ {print $2 " MiB total, " $7 " MiB available"}')"
echo "Disk(/): $(df -h / | awk 'NR==2 {print $2 " total, " $4 " free"}')"
echo "systemd: $(systemctl is-system-running 2>&1 | head -1)"
for tool in go python3 mysql redis-server etcd kafka-server-start.sh minio turnserver protoc goctl k6; do
  path="$(command -v "$tool" 2>/dev/null || true)"
  if [ -n "$path" ]; then echo "tool:$tool=$path"; else echo "tool:$tool=UNAVAILABLE"; fi
done
echo "go: $(/usr/bin/go version 2>&1 || echo UNAVAILABLE)"
echo "python3: $(python3 --version 2>/dev/null || echo UNAVAILABLE)"
echo "mysql: $(mysql --version 2>/dev/null || echo UNAVAILABLE)"
echo "redis: $(redis-server --version 2>/dev/null || echo UNAVAILABLE)"
echo "etcd: $(etcd --version 2>/dev/null | head -1 || echo UNAVAILABLE)"
'@
$probeB64 = [Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes($probeScript))
$probeResult = (wsl.exe -d $Distro -- bash -c "echo $probeB64 | base64 -d | bash" 2>&1 | Out-String).Trim()
Add-Line '```text'
$probeResult -split "`r?`n" | ForEach-Object { Add-Line $_ }
Add-Line '```'
Add-Line ""

Add-Line "## 4. 组件状态汇总"
Add-Line ""
Add-Line "| 组件 | 状态 | 说明 |"
Add-Line "| --- | --- | --- |"
$checks = @(
    @{ Name = "WSL2 + systemd"; Pattern = 'systemd: running'; Note = '基础运行环境' },
    @{ Name = "WSL Go"; Pattern = 'go: go version'; Note = '用于 Linux 目标构建' },
    @{ Name = "MySQL"; Pattern = 'mysql:.*Ver'; Note = 'core 组' },
    @{ Name = "Redis"; Pattern = 'redis:.*v='; Note = 'core 组' },
    @{ Name = "etcd"; Pattern = 'etcd : version'; Note = 'core 组' },
    @{ Name = "Kafka"; Pattern = 'tool:kafka-server-start.sh=/'; Note = 'full 组' },
    @{ Name = "MinIO"; Pattern = 'tool:minio=/'; Note = 'full 组' },
    @{ Name = "coturn"; Pattern = 'tool:turnserver=/'; Note = 'full 组' },
    @{ Name = "protoc/goctl/k6"; Pattern = 'tool:protoc=/'; Note = '仅压测/契约工具，非运行时依赖' }
)
foreach ($c in $checks) {
    if ($probeResult -match $c.Pattern) { $state = "已安装/就绪" } else { $state = "未安装/未运行" }
    Add-Line "| $($c.Name) | $state | $($c.Note) |"
}
Add-Line ""
Add-Line "> 说明：中间件安装需要 root 权限并通过 ``deploy/wsl/setup.sh`` 执行；在未获得明确安装授权前，本记录只如实反映探测结果。"
Add-Line ""

$target = Join-Path $RepoRoot $OutFile
$dir = Split-Path -Parent $target
if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir -Force | Out-Null }
Set-Content -Path $target -Value ($lines -join "`n") -Encoding UTF8
Write-Output "wrote $target"