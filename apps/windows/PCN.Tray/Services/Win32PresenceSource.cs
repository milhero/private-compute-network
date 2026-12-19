using System.Runtime.InteropServices;
using PCN.Core.Presence;

namespace PCN.Tray.Services;

/// <summary>Reads the signed-in session: is a full-screen program in front, and how long since the last input.</summary>
internal sealed class Win32PresenceSource : IPresenceSource
{
    public PresenceSample Sample()
    {
        var fullscreen = NativeMethods.SHQueryUserNotificationState(out var state) >= 0
            && PresenceMath.IsFullscreen((UserNotificationState)state);

        var info = new NativeMethods.LastInputInfo { Size = (uint)Marshal.SizeOf<NativeMethods.LastInputInfo>() };
        // If the input time cannot be read, report "just now": better to keep a PC awake than to
        // let the agent shut down a machine someone is using.
        var idle = NativeMethods.GetLastInputInfo(ref info)
            ? PresenceMath.IdleFromTicks(NativeMethods.GetTickCount(), info.Time)
            : TimeSpan.Zero;

        CpuTimes? cpu = NativeMethods.GetSystemTimes(out var idleTime, out var kernelTime, out var userTime)
            ? new CpuTimes(idleTime, kernelTime, userTime)
            : null;

        var status = new NativeMethods.MemoryStatus { Length = (uint)Marshal.SizeOf<NativeMethods.MemoryStatus>() };
        HostMemory? memory = NativeMethods.GlobalMemoryStatusEx(ref status)
            ? new HostMemory((long)status.AvailablePhysical, (long)status.TotalPhysical)
            : null;

        return new PresenceSample(fullscreen, idle, cpu, memory);
    }
}
