using PCN.Core.Models;
using PCN.Core.State;

namespace PCN.Core.Display;

/// <summary>How a device is shown.</summary>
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

/// <summary>A device in the sidebar: its state and the load of its busiest part, null while it is away.</summary>
public sealed record SidebarDevice(Device Device, DeviceShow State, double? Load, bool IsThisDevice);

public sealed record SidebarModel(IReadOnlyList<SidebarDevice> Devices, int Waiting);

public static class Sidebar
{
    /// <summary>
    /// This device first, then the others by name, whatever they do, so a device keeps its place.
    /// Only those that were never online come last.
    /// </summary>
    public static SidebarModel Build(NetworkState state)
    {
        var devices = state.SortedDevices.Where(d => d.RunsJobs).Select(d =>
        {
            var show = Show(d);
            var live = show is not (DeviceShow.Offline or DeviceShow.NotSetUp);
            return new SidebarDevice(d, show, live ? d.Load.Busiest.Percent : null, d.Name == state.ThisDeviceName);
        })
        .OrderBy(d => d.State == DeviceShow.NotSetUp ? 1 : 0)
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
}
