# Runs inside the Windows VM of a job (see workspace.go).
#   in : extracts the parts of the workspace, all at the same time, after removing the files
#        of workspace.delete (a VM that kept the workspace of an earlier job).
#   out: delivers what the job changed, compared with the list the controller sent: a zip
#        with the new and changed files and a list that also names the removed ones.
#        With a tag (the number of a gate) the names are workspace.out.<tag>.zip and .list.
# Any failure ends with a code other than 0; on "out" the caller then sends everything.
param([string]$mode = 'in', [string]$tag = '')
$ErrorActionPreference = 'Stop'
$share = Split-Path -Parent $MyInvocation.MyCommand.Path
$ws = 'C:\w\workspace'
$tab = [string][char]9
$out = 'workspace.out'
if ($tag -ne '') { $out = 'workspace.out.' + $tag }

if ($mode -eq 'in') {
    $parts = @(Get-ChildItem -LiteralPath $share | Where-Object { $_.Name -match '^workspace\.\d+\.tar$' })
    if ($parts.Count -eq 0) { Write-Output 'Nenhuma parte do workspace no compartilhamento.'; exit 2 }
    # A VM that kept the workspace of the job before: what is no longer in it goes first.
    $gone = Join-Path $share 'workspace.delete'
    if (Test-Path -LiteralPath $gone) {
        try {
            foreach ($rel in [IO.File]::ReadLines($gone, (New-Object System.Text.UTF8Encoding $false))) {
                if ($rel -eq '') { continue }
                $old = Join-Path $ws $rel.Replace('/', '\')
                if ([IO.File]::Exists($old)) {
                    [IO.File]::SetAttributes($old, [IO.FileAttributes]::Normal)
                    [IO.File]::Delete($old)
                }
                # A folder left empty goes too: a file may come in its place.
                $dir = Split-Path -Parent $old
                while ($dir.Length -gt $ws.Length -and [IO.Directory]::Exists($dir) -and -not ([IO.Directory]::EnumerateFileSystemEntries($dir).GetEnumerator().MoveNext())) {
                    [IO.Directory]::Delete($dir)
                    $dir = Split-Path -Parent $dir
                }
            }
        } catch {
            Write-Output ('Limpeza do workspace mantido na VM falhou: ' + $_.Exception.Message)
            exit 3
        }
    }
    # A part without files is only the end mark of the archive.
    $parts = @($parts | Where-Object { $_.Length -gt 1024 })
    if ($parts.Count -eq 0) { exit 0 }
    # What tar says goes to a file: a process started here does not write to the output of the job.
    $jobs = @($parts | ForEach-Object { Start-Process tar -ArgumentList '-xf', $_.FullName, '-C', $ws -NoNewWindow -PassThru -RedirectStandardError ('C:\w\' + $_.Name + '.err') })
    # WaitForExit, not Wait-Process: that one fails when a small part ends before it looks.
    $jobs | ForEach-Object { $null = $_.Handle }
    $jobs | ForEach-Object { $_.WaitForExit() }
    $failed = @($jobs | Where-Object { $_.ExitCode -ne 0 }).Count
    foreach ($part in $parts) {
        $said = 'C:\w\' + $part.Name + '.err'
        if ($failed -gt 0 -and (Test-Path -LiteralPath $said)) { Get-Content -LiteralPath $said -TotalCount 20 | ForEach-Object { Write-Output ($part.Name + ': ' + $_) } }
        Remove-Item -LiteralPath $said -Force -ErrorAction SilentlyContinue
    }
    if ($failed -gt 0) { exit 1 }
    exit 0
}

try {
    Add-Type -AssemblyName System.IO.Compression
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $utf8 = New-Object System.Text.UTF8Encoding $false
    $epoch = New-Object DateTime 1970, 1, 1, 0, 0, 0, ([DateTimeKind]::Utc)

    # What the controller sent: size, time (seconds since 1970, UTC) and path of every file.
    $known = New-Object 'System.Collections.Generic.Dictionary[string,string]' ([StringComparer]::Ordinal)
    foreach ($line in [IO.File]::ReadLines((Join-Path $share 'workspace.list'), $utf8)) {
        $f = $line.Split($tab, 3)
        if ($f.Count -eq 3) { $known[$f[2]] = $f[0] + $tab + $f[1] }
    }

    $list = New-Object System.Collections.Generic.List[string]
    $changed = New-Object System.Collections.Generic.List[string]
    $root = New-Object IO.DirectoryInfo $ws
    foreach ($file in $root.EnumerateFiles('*', [IO.SearchOption]::AllDirectories)) {
        if ($file.Attributes -band [IO.FileAttributes]::ReparsePoint) { continue }
        $rel = $file.FullName.Substring($ws.Length + 1).Replace('\', '/')
        $seconds = [long][Math]::Floor(($file.LastWriteTimeUtc - $epoch).TotalSeconds)
        $before = $null
        if ($known.TryGetValue($rel, [ref]$before)) {
            [void]$known.Remove($rel)
            $p = $before.Split($tab)
            if ([long]$p[0] -eq $file.Length -and [Math]::Abs($seconds - [long]$p[1]) -lt 2) { continue }
        }
        $changed.Add($rel)
        $list.Add('C' + $tab + $file.Length + $tab + $seconds + $tab + $rel)
    }
    # What is left in the list of the controller no longer exists.
    foreach ($rel in $known.Keys) { $list.Add('D' + $tab + $rel) }

    # The zip is written on the local disk and goes to the share as one file.
    $local = 'C:\w\workspace.out.zip'
    if (Test-Path -LiteralPath $local) { Remove-Item -LiteralPath $local -Force }
    $zip = [IO.Compression.ZipFile]::Open($local, [IO.Compression.ZipArchiveMode]::Create, $utf8)
    try {
        foreach ($rel in $changed) {
            [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, (Join-Path $ws $rel.Replace('/', '\')), $rel, [IO.Compression.CompressionLevel]::Fastest)
        }
    } finally { $zip.Dispose() }

    [IO.File]::WriteAllLines((Join-Path $share ($out + '.list')), $list, $utf8)
    Copy-Item -LiteralPath $local -Destination (Join-Path $share ($out + '.zip.tmp')) -Force
    # The final name is the sign that the delivery is complete.
    Move-Item -LiteralPath (Join-Path $share ($out + '.zip.tmp')) -Destination (Join-Path $share ($out + '.zip')) -Force
    Remove-Item -LiteralPath $local -Force
    exit 0
} catch {
    Write-Output ('Entrega parcial do workspace falhou: ' + $_.Exception.Message)
    exit 1
}
