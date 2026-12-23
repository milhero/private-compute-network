using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Core.Display;

/// <summary>How a device is shown in the sidebar.</summary>
public enum DeviceShow
{
    Ready,
    Computing,
    Paused,
    Blocked,
    Offline,
    /// <summary>Known to the hub but never online: greyed out, "not set up yet".</summary>
    NotSetUp,
}

/// <summary>
/// A device in the sidebar: its state, the load of its busiest part now and in each of the last 60 minutes
/// (oldest first; null where no heartbeat came).
/// </summary>
public sealed record SidebarDevice(Device Device, DeviceShow State, double? Load, IReadOnlyList<double?> Curve, bool IsThisDevice);

public sealed record SidebarModel(IReadOnlyList<SidebarDevice> Devices, int Waiting);

public static class Sidebar
{
    public const int CurveMinutes = 60;

    public static SidebarModel Build(NetworkState state, LoadHistory load, DateTimeOffset now)
    {
        var me = state.ThisDeviceName;
        var devices = state.Devices.Where(d => d.RunsJobs).Select(d =>
        {
            var show = Show(d);
            var live = show is not (DeviceShow.Offline or DeviceShow.NotSetUp);
            return new SidebarDevice(d, show, live ? d.Load.Busiest.Percent : null,
                show == DeviceShow.NotSetUp ? new double?[CurveMinutes] : Curve(load.For(d.Name), now), d.Name == me);
        })
        .OrderBy(d => d.IsThisDevice ? 0 : d.State == DeviceShow.NotSetUp ? 3 : d.State == DeviceShow.Offline ? 2 : 1)
        .ThenBy(d => d.Device.Name, StringComparer.OrdinalIgnoreCase)
        .ToList();
        return new SidebarModel(devices, state.Jobs.Count(j => j.State == JobState.Queued));
    }

    public static DeviceShow Show(Device d)
    {
        if (!d.Online && d.LastSeen is null) return DeviceShow.NotSetUp;
        return DeviceActivities.Of(d) switch
        {
            DeviceActivity.Offline => DeviceShow.Offline,
            DeviceActivity.Computing => DeviceShow.Computing,
            DeviceActivity.Paused => DeviceShow.Paused,
            DeviceActivity.Blocked => DeviceShow.Blocked,
            _ => DeviceShow.Ready,
        };
    }

    private static double?[] Curve(IReadOnlyList<LoadPoint> points, DateTimeOffset now)
    {
        var curve = new double?[CurveMinutes];
        var start = now.AddMinutes(-CurveMinutes);
        foreach (var p in points)
        {
            var i = (int)Math.Floor((p.At - start).TotalMinutes);
            if (i >= 0 && i < CurveMinutes) curve[i] = Math.Clamp(p.Percent, 0, 100);
        }
        return curve;
    }
}
