# Runs inside the Windows VM of a job (see workspace.go).
#   in : extracts the parts of the workspace, all at the same time, after removing the files
#        of workspace.delete (a VM that kept the workspace of an earlier job).
#   out: delivers what the job changed, compared with the list the controller sent: a zip
#        with the new and changed files and a list that also names the removed ones.
#        With a tag (the number of a gate) the names are workspace.out.<tag>.zip and .list.
#   The seed of the bench (seed.N.tar, pool.go and vmbench.go): on the first job of a new VM for a
#        demand, what git ignores that the VM before left (build output), extracted after the
#        workspace without overwriting any file. Its failure does not fail the job: the files of
#        the seed (seed.list) are removed, seed.failed says why, and the job goes on with a cold
#        VM, which the controller discards after it (a file the extraction cut may be left). seed.ok
#        holds the milliseconds of the extraction.
# Any failure ends with a code other than 0; on "out" the caller then sends everything.
param([string]$mode = 'in', [string]$tag = '')
$ErrorActionPreference = 'Stop'
$share = Split-Path -Parent $MyInvocation.MyCommand.Path
$ws = 'C:\w\workspace'
$tab = [string][char]9
$out = 'workspace.out'
if ($tag -ne '') { $out = 'workspace.out.' + $tag }

# Extract extracts the parts at the same time and returns how many failed. Started by .NET, not by
# Start-Process: Windows PowerShell loses the exit code of a process of Start-Process that ends
# before its handle is read (a small part), and the extraction was given as failed (seen in a real
# VM; the same as fontes.ps1). What tar says is read here and written to the output of the job by
# this script, never by tar itself.
function Extract($parts, $flags) {
    $jobs = @()
    foreach ($part in $parts) {
        $info = New-Object Diagnostics.ProcessStartInfo 'tar.exe'
        $info.Arguments = '-x' + $flags.Trim().TrimStart('-') + 'f "' + $part.FullName + '" -C "' + $ws + '"'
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
        # Not Write-Output: in a function it would be part of what the function returns.
        foreach ($line in $said) { [Console]::Out.WriteLine($job.Name + ': ' + $line.TrimEnd()) }
        [Console]::Out.WriteLine($job.Name + ': tar terminou com codigo ' + $job.Process.ExitCode)
    }
    return $failed
}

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
    if ((Extract $parts '') -gt 0) { exit 1 }
    $seeds = @(Get-ChildItem -LiteralPath $share | Where-Object { $_.Name -match '^seed\.\d+\.tar$' -and $_.Length -gt 1024 })
    if ($seeds.Count -gt 0) {
        $clock = [Diagnostics.Stopwatch]::StartNew()
        # -k: a file the workspace already has (a versioned one) is never replaced by the seed.
        $failed = Extract $seeds '-k '
        $clock.Stop()
        if ($failed -eq 0) {
            [IO.File]::WriteAllText((Join-Path $share 'seed.ok'), [string]$clock.ElapsedMilliseconds)
        } else {
            $why = 'extracao terminou com erro em ' + $failed + ' parte(s)'
            try {
                foreach ($line in [IO.File]::ReadLines((Join-Path $share 'seed.list'), (New-Object System.Text.UTF8Encoding $false))) {
                    $f = $line.Split($tab, 3)
                    if ($f.Count -ne 3) { continue }
                    $old = Join-Path $ws $f[2].Replace('/', '\')
                    if (-not [IO.File]::Exists($old)) { continue }
                    # Only a file as the seed brought it: one the workspace had (-k kept it) stays.
                    $file = New-Object IO.FileInfo $old
                    $seconds = [long][Math]::Floor(($file.LastWriteTimeUtc - (New-Object DateTime 1970, 1, 1, 0, 0, 0, ([DateTimeKind]::Utc))).TotalSeconds)
                    if ($file.Length -ne [long]$f[0] -or [Math]::Abs($seconds - [long]$f[1]) -ge 2) { continue }
                    [IO.File]::SetAttributes($old, [IO.FileAttributes]::Normal)
                    [IO.File]::Delete($old)
                }
            } catch {
                $why = $why + '; limpeza falhou: ' + $_.Exception.Message
            }
            Write-Output ('Bancada da demanda nao restaurada na VM: ' + $why + '. A etapa segue com a VM fria.')
            [IO.File]::WriteAllText((Join-Path $share 'seed.failed'), $why)
        }
    }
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
    # The files of the workspace, without going into a link to a folder (a junction, a symbolic link):
    # what is behind one is delivered where it really is, or is not of the workspace. Followed, the
    # build output a project reaches through a junction (out -> out-profiles\<name>) was delivered
    # twice, and the bench gave a new VM a real folder where the project keeps its junction: the
    # build of the project refused it (decision 108, seen in a real VM).
    $todo = New-Object 'System.Collections.Generic.Stack[string]'
    $todo.Push($ws)
    while ($todo.Count -gt 0) {
        $current = New-Object IO.DirectoryInfo $todo.Pop()
        foreach ($file in $current.EnumerateFileSystemInfos()) {
            if ($file.Attributes -band [IO.FileAttributes]::ReparsePoint) { continue }
            if ($file.Attributes -band [IO.FileAttributes]::Directory) { $todo.Push($file.FullName); continue }
            $rel = $file.FullName.Substring($ws.Length + 1).Replace('\', '/')
            $seconds = [long][Math]::Floor(($file.LastWriteTimeUtc - $epoch).TotalSeconds)
            $before = $null
            if ($known.TryGetValue($rel, [ref]$before)) {
                [void]$known.Remove($rel)
                $p = $before.Split($tab)
                if ([long]$p[0] -eq $file.Length -and [Math]::Abs($seconds - [long]$p[1]) -lt 2) { continue }
                # A pack of git is named after its content, and git renews its time, not its bytes,
                # when an object it already holds is written again (git add -N writes the empty
                # blob). With the name and the size it had it is the same file: delivering it
                # would send the whole repository back (seen in a real VM: a pack of 2 GB).
                if ([long]$p[0] -eq $file.Length -and $rel.StartsWith('.git/objects/pack/pack-', [StringComparison]::Ordinal)) { continue }
            }
            $changed.Add($rel)
            $list.Add('C' + $tab + $file.Length + $tab + $seconds + $tab + $rel)
        }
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
