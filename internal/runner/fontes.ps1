# Runs inside the Windows VM of a job (see vmsources.go): the sources of consultation, outside the
# workspace, in C:\w\fontes\<slug>.
#   in   : makes C:\w\fontes hold exactly what fontes.list names. "S <slug>" replaces the folder of
#          the source whole by the parts fonte.<slug>.N.tar of the share, extracted at the same
#          time and then removed from the share; "K <slug>" keeps the folder of an earlier job of
#          this VM; any other folder goes. After each source, fonte.<slug>.ready in the share; at
#          the end, fontes.ready. What each source holds right after the extraction is recorded
#          outside it, for the check.
#   check: compares each source of the list with that record and writes fontes.check in the
#          share: the slug, a tab and "ok" or "changed".
# A failure writes the slug of the source in fontes.falha and ends with a code other than 0.
param([string]$mode = 'in', [string]$base = 'C:\w')
$ErrorActionPreference = 'Stop'
$share = Split-Path -Parent $MyInvocation.MyCommand.Path
$root = Join-Path $base 'fontes'
$state = Join-Path $base 'fontes.estado'
$utf8 = New-Object System.Text.UTF8Encoding $false
$tab = [string][char]9

# The names, sizes and times of a folder, without following links: a link the job created is
# listed as a link and makes the source differ.
function Get-Inventory([string]$dir) {
    $lines = New-Object System.Collections.Generic.List[string]
    $todo = New-Object System.Collections.Generic.Stack[string]
    $todo.Push($dir)
    while ($todo.Count -gt 0) {
        $current = New-Object IO.DirectoryInfo $todo.Pop()
        foreach ($entry in $current.EnumerateFileSystemInfos()) {
            $rel = $entry.FullName.Substring($dir.Length + 1)
            if ($entry.Attributes -band [IO.FileAttributes]::ReparsePoint) {
                $lines.Add($rel + $tab + 'link')
            } elseif ($entry -is [IO.DirectoryInfo]) {
                $lines.Add($rel + $tab + 'dir')
                $todo.Push($entry.FullName)
            } else {
                $lines.Add($rel + $tab + $entry.Length + $tab + $entry.LastWriteTimeUtc.Ticks)
            }
        }
    }
    $lines.Sort([StringComparer]::Ordinal)
    return [string]::Join("`n", $lines)
}

# rd does not follow a junction the job may have left inside (Remove-Item of Windows PowerShell
# would delete what it points to).
function Remove-Folder([string]$dir) {
    if (-not [IO.Directory]::Exists($dir)) { return }
    # Its messages stay in cmd: an error line on stderr would stop this script before the check.
    & cmd.exe /d /c ('rd /s /q "' + $dir + '" >nul 2>&1')
    if ([IO.Directory]::Exists($dir)) { throw ('pasta em uso ou protegida: ' + $dir) }
}

$list = New-Object System.Collections.Generic.List[string[]]
foreach ($line in [IO.File]::ReadAllLines((Join-Path $share 'fontes.list'), $utf8)) {
    $f = $line.Split($tab)
    if ($f.Count -eq 2 -and $f[1] -ne '') { $list.Add($f) }
}

if ($mode -eq 'check') {
    try {
        $watch = [Diagnostics.Stopwatch]::StartNew()
        $entries = 0
        $answer = New-Object System.Collections.Generic.List[string]
        foreach ($f in $list) {
            $slug = $f[1]
            $result = 'changed'
            try {
                $dir = Join-Path $root $slug
                $record = Join-Path $state ($slug + '.txt')
                if ([IO.Directory]::Exists($dir) -and [IO.File]::Exists($record)) {
                    $now = Get-Inventory $dir
                    if ($now -ne '') { $entries += $now.Split("`n").Count }
                    if ($now -ceq [IO.File]::ReadAllText($record, $utf8)) { $result = 'ok' }
                }
            } catch { }
            if ($result -ne 'ok') { Write-Output ('Fonte de consulta ' + $slug + ' alterada nesta VM: o proximo trabalho recebe de novo a copia do commit congelado.') }
            $answer.Add($slug + $tab + $result)
        }
        [IO.File]::WriteAllLines((Join-Path $share 'fontes.check.tmp'), $answer, $utf8)
        Move-Item -LiteralPath (Join-Path $share 'fontes.check.tmp') -Destination (Join-Path $share 'fontes.check') -Force
        # What the check costs at the end of every job of a kept VM.
        Write-Output ('Conferencia das fontes de consulta: ' + $list.Count + ' fonte(s), ' + $entries + ' arquivos e pastas, ' + [Math]::Round($watch.Elapsed.TotalSeconds, 1) + ' s na VM.')
        exit 0
    } catch {
        Write-Output ('Conferencia das fontes de consulta falhou: ' + $_.Exception.Message)
        exit 1
    }
}

$slug = ''
try {
    $wanted = @{}
    foreach ($f in $list) { $wanted[$f[1]] = $true }
    foreach ($dir in @($root, $state)) { [void][IO.Directory]::CreateDirectory($dir) }
    # What the VM must not hold: a source the demand no longer has, or anything else in the folder.
    foreach ($entry in @(Get-ChildItem -LiteralPath $root -Force)) {
        if (-not $wanted.ContainsKey($entry.Name)) {
            if ($entry -is [IO.DirectoryInfo]) { Remove-Folder $entry.FullName } else { $entry.Delete() }
        }
    }
    foreach ($entry in @(Get-ChildItem -LiteralPath $state -Force)) {
        if (-not $wanted.ContainsKey([IO.Path]::GetFileNameWithoutExtension($entry.Name))) { $entry.Delete() }
    }
    foreach ($f in $list) {
        $slug = $f[1]
        $dir = Join-Path $root $slug
        $record = Join-Path $state ($slug + '.txt')
        if ($f[0] -eq 'K') {
            if (-not ([IO.Directory]::Exists($dir) -and [IO.File]::Exists($record))) { throw 'a VM nao tem mais esta fonte' }
            continue
        }
        if ($f[0] -ne 'S') { throw ('linha invalida na lista de fontes: ' + $f[0]) }
        $watch = [Diagnostics.Stopwatch]::StartNew()
        # The folder is replaced whole: no file of another commit stays.
        if ([IO.File]::Exists($record)) { [IO.File]::Delete($record) }
        Remove-Folder $dir
        [void][IO.Directory]::CreateDirectory($dir)
        $pattern = '^fonte\.' + [regex]::Escape($slug) + '\.\d+\.tar$'
        $parts = @(Get-ChildItem -LiteralPath $share | Where-Object { $_.Name -match $pattern })
        if ($parts.Count -eq 0) { throw 'nenhuma parte da fonte no compartilhamento' }
        # A part without files is only the end mark of the archive.
        $full = @($parts | Where-Object { $_.Length -gt 1024 })
        # Started by .NET, not by Start-Process: Windows PowerShell loses the exit code of a process
        # of Start-Process that ends before its handle is read (a small part). What tar says is
        # read here, never written to the output of the job by tar itself.
        $jobs = @()
        foreach ($part in $full) {
            $info = New-Object Diagnostics.ProcessStartInfo 'tar.exe'
            $info.Arguments = '-xf "' + $part.FullName + '" -C "' + $dir + '"'
            $info.UseShellExecute = $false
            $info.CreateNoWindow = $true
            $info.RedirectStandardOutput = $true
            $info.RedirectStandardError = $true
            $process = [Diagnostics.Process]::Start($info)
            $jobs += New-Object PSObject -Property @{ Name = $part.Name; Process = $process; Out = $process.StandardOutput.ReadToEndAsync(); Err = $process.StandardError.ReadToEndAsync() }
        }
        foreach ($job in $jobs) { $job.Process.WaitForExit() }
        $failed = 0
        foreach ($job in $jobs) {
            if ($job.Process.ExitCode -eq 0) { continue }
            $failed++
            $said = @(($job.Err.Result + $job.Out.Result).Split("`n") | Where-Object { $_.Trim() -ne '' } | Select-Object -First 20)
            foreach ($line in $said) { Write-Output ($job.Name + ': ' + $line.TrimEnd()) }
            Write-Output ($job.Name + ': tar terminou com codigo ' + $job.Process.ExitCode)
        }
        if ($failed -gt 0) { throw 'a extracao falhou' }
        $inventory = Get-Inventory $dir
        [IO.File]::WriteAllText($record, $inventory, $utf8)
        # The copy in the share has served.
        foreach ($part in $parts) { try { $part.Delete() } catch { } }
        $files = 0
        if ($inventory -ne '') { $files = @($inventory.Split("`n") | Where-Object { -not $_.EndsWith($tab + 'dir') }).Count }
        Write-Output ('Fonte de consulta ' + $slug + ': ' + $files + ' arquivos em ' + $dir + ' (' + [Math]::Round($watch.Elapsed.TotalSeconds, 1) + ' s na VM).')
        [IO.File]::WriteAllText((Join-Path $share ('fonte.' + $slug + '.ready')), '1')
    }
    $slug = ''
    [IO.File]::WriteAllText((Join-Path $share 'fontes.ready'), '1')
    exit 0
} catch {
    Write-Output ('Falha ao preparar a fonte de consulta ' + $slug + ' na VM: ' + $_.Exception.Message)
    try { [IO.File]::WriteAllText((Join-Path $share 'fontes.falha'), $slug, $utf8) } catch { }
    exit 1
}
