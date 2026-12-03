# Mantem somente o go2rtc do visualizador vinculado a vida deste PowerShell.
# KILL_ON_JOB_CLOSE funciona tambem quando fechar o console impede o finally.
if (-not ('NvrWindowsViewer.ProcessGroup' -as [type])) {
    Add-Type -TypeDefinition @'
using System;
using System.ComponentModel;
using System.Runtime.InteropServices;
using Microsoft.Win32.SafeHandles;

namespace NvrWindowsViewer {
    internal sealed class JobHandle : SafeHandleZeroOrMinusOneIsInvalid {
        public JobHandle() : base(true) { }
        protected override bool ReleaseHandle() { return Native.CloseHandle(handle); }
    }

    internal static class Native {
        [DllImport("kernel32.dll", CharSet=CharSet.Unicode, SetLastError=true)]
        internal static extern JobHandle CreateJobObject(IntPtr attributes, string name);
        [DllImport("kernel32.dll", SetLastError=true)]
        [return: MarshalAs(UnmanagedType.Bool)]
        internal static extern bool SetInformationJobObject(JobHandle job, int infoClass, IntPtr info, uint length);
        [DllImport("kernel32.dll", SetLastError=true)]
        [return: MarshalAs(UnmanagedType.Bool)]
        internal static extern bool AssignProcessToJobObject(JobHandle job, IntPtr process);
        [DllImport("kernel32.dll", SetLastError=true)]
        [return: MarshalAs(UnmanagedType.Bool)]
        internal static extern bool CloseHandle(IntPtr handle);
    }

    [StructLayout(LayoutKind.Sequential)]
    internal struct BasicLimits {
        internal long ProcessTime, JobTime;
        internal uint Flags;
        internal UIntPtr MinimumWorkingSet, MaximumWorkingSet;
        internal uint ActiveProcessLimit;
        internal UIntPtr Affinity;
        internal uint PriorityClass, SchedulingClass;
    }
    [StructLayout(LayoutKind.Sequential)]
    internal struct IoCounters {
        internal ulong ReadOperations, WriteOperations, OtherOperations;
        internal ulong ReadBytes, WriteBytes, OtherBytes;
    }
    [StructLayout(LayoutKind.Sequential)]
    internal struct ExtendedLimits {
        internal BasicLimits Basic;
        internal IoCounters Io;
        internal UIntPtr ProcessMemory, JobMemory, PeakProcessMemory, PeakJobMemory;
    }

    public sealed class ProcessGroup : IDisposable {
        private JobHandle job;
        public ProcessGroup() {
            job = Native.CreateJobObject(IntPtr.Zero, null);
            if (job.IsInvalid) { int error=Marshal.GetLastWin32Error(); job.Dispose(); throw new Win32Exception(error, "CreateJobObject"); }
            ExtendedLimits info = new ExtendedLimits();
            info.Basic.Flags = 0x00002000; // JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
            int size=Marshal.SizeOf(typeof(ExtendedLimits));
            IntPtr buffer=Marshal.AllocHGlobal(size);
            try {
                Marshal.StructureToPtr(info, buffer, false);
                if (!Native.SetInformationJobObject(job, 9, buffer, (uint)size)) {
                    int error=Marshal.GetLastWin32Error(); job.Dispose(); job=null;
                    throw new Win32Exception(error, "SetInformationJobObject");
                }
            } finally { Marshal.FreeHGlobal(buffer); }
        }
        public void Assign(IntPtr processHandle) {
            if (job==null || job.IsClosed) throw new ObjectDisposedException("ProcessGroup");
            if (!Native.AssignProcessToJobObject(job, processHandle)) throw new Win32Exception(Marshal.GetLastWin32Error(), "AssignProcessToJobObject");
        }
        public void Dispose() { if (job!=null) { job.Dispose(); job=null; } }
    }
}
'@
}
