# Runs one job of a kept VM (see pool.go): job.cmd of this folder, inside a Windows job object.
# When this script ends, Windows ends every process the job started and left running, so the
# next job of the VM does not find a program with a window or a compiler server of this one.
# The exit status goes to session.exit, renamed into place: when it exists, it is complete.
$share = Split-Path -Parent $MyInvocation.MyCommand.Path
$code = 96
try {
    try {
        Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class PraxisJob {
    [DllImport("kernel32.dll", CharSet = CharSet.Unicode, SetLastError = true)]
    static extern IntPtr CreateJobObject(IntPtr attributes, string name);
    [DllImport("kernel32.dll", SetLastError = true)]
    static extern bool SetInformationJobObject(IntPtr job, int kind, IntPtr info, uint length);
    [DllImport("kernel32.dll", SetLastError = true)]
    static extern bool AssignProcessToJobObject(IntPtr job, IntPtr process);
    [DllImport("kernel32.dll")]
    static extern IntPtr GetCurrentProcess();
    [StructLayout(LayoutKind.Sequential)]
    struct Basic {
        public long PerProcessUserTimeLimit, PerJobUserTimeLimit;
        public uint LimitFlags;
        public UIntPtr MinimumWorkingSetSize, MaximumWorkingSetSize;
        public uint ActiveProcessLimit;
        public UIntPtr Affinity;
        public uint PriorityClass, SchedulingClass;
    }
    [StructLayout(LayoutKind.Sequential)]
    struct Counters { public ulong a, b, c, d, e, f; }
    [StructLayout(LayoutKind.Sequential)]
    struct Extended {
        public Basic Basic;
        public Counters Io;
        public UIntPtr ProcessMemoryLimit, JobMemoryLimit, PeakProcessMemoryUsed, PeakJobMemoryUsed;
    }
    // The handle of the job object is never closed: it goes with this process, and Windows
    // then ends what is left in the job (JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE).
    public static bool Enter() {
        IntPtr job = CreateJobObject(IntPtr.Zero, null);
        if (job == IntPtr.Zero) return false;
        Extended info = new Extended();
        info.Basic.LimitFlags = 0x2000;
        int length = Marshal.SizeOf(typeof(Extended));
        IntPtr memory = Marshal.AllocHGlobal(length);
        Marshal.StructureToPtr(info, memory, false);
        bool ok = SetInformationJobObject(job, 9, memory, (uint)length) && AssignProcessToJobObject(job, GetCurrentProcess());
        Marshal.FreeHGlobal(memory);
        return ok;
    }
}
'@
        if (-not [PraxisJob]::Enter()) { Write-Output 'Praxis: sem objeto de trabalho do Windows; processos deixados por esta etapa seguem abertos.' }
    } catch {
        Write-Output ('Praxis: sem objeto de trabalho do Windows (' + $_.Exception.Message + '); processos deixados por esta etapa seguem abertos.')
    }
    & cmd.exe /d /c (Join-Path $share 'job.cmd')
    $code = $LASTEXITCODE
} finally {
    $tmp = Join-Path $share 'session.tmp'
    [IO.File]::WriteAllText($tmp, [string]$code + "`r`n")
    Move-Item -LiteralPath $tmp -Destination (Join-Path $share 'session.exit') -Force
}
exit $code
