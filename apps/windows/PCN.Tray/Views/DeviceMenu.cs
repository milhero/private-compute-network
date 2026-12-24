using Microsoft.UI.Xaml.Controls;
using PCN.Core.Display;
using PCN.Core.Models;

namespace PCN.Tray.Views;

/// <summary>What the apps offer to do with a device, for its row in the sidebar and its page.</summary>
internal static class DeviceMenu
{
    /// <summary>Changes when the menu would offer something else.</summary>
    public static string Key(Device device, DateTimeOffset now) => string.Join("|",
        device.Name, device.RunsJobs, device.Paused.IsPaused(), !device.Online && device.Wakeable, device.ExtensionAt(now)?.Until, now.ToUnixTimeSeconds() / 1800);

    /// <summary>Wake up for a sleeping device, pause or resume, and computing on until a time.</summary>
    public static MenuFlyout Create(ViewContext ctx, Device device, DateTimeOffset now)
    {
        var t = ctx.Texts;
        var menu = new MenuFlyout();
        if (!device.Online && device.Wakeable)
        {
            menu.Items.Add(Item(t[TextKeys.WakeDevice], Glyphs.Refresh, () => ctx.Actions.Wake(device.Name)));
            if (device.RunsJobs) menu.Items.Add(new MenuFlyoutSeparator());
        }
        if (!device.RunsJobs) return menu;
        if (device.Paused.IsPaused())
        {
            menu.Items.Add(Item(t[TextKeys.ResumeDevice], Glyphs.Play, () => ctx.Actions.PauseDevice(device.Name, PauseMode.Off)));
        }
        else
        {
            var pause = new MenuFlyoutSubItem { Text = t[TextKeys.PauseDevice], Icon = new FontIcon { Glyph = Glyphs.Pause } };
            foreach (var choice in PauseChoices(ctx, device, now)) pause.Items.Add(choice);
            menu.Items.Add(pause);
        }
        var extend = new MenuFlyoutSubItem { Text = t[TextKeys.Extend], Icon = new FontIcon { Glyph = Glyphs.Clock } };
        foreach (var time in ExtensionTimes.Suggested(now, ctx.Data.Zone))
            extend.Items.Add(Item(t.ExtensionTimeName(time), null, () => ctx.Actions.Extend(device.Name, time.Until)));
        extend.Items.Add(Item(t[TextKeys.ExtendOther], null, () => ctx.Actions.AskExtend(device.Name)));
        menu.Items.Add(extend);
        if (device.ExtensionAt(now) is not null)
            menu.Items.Add(Item(t[TextKeys.ExtendedEndNow], null, () => ctx.Actions.Extend(device.Name, null)));
        return menu;
    }

    /// <summary>Now, or once the running job is done. Pausing now also ends an exception, and says so.</summary>
    public static IEnumerable<MenuFlyoutItem> PauseChoices(ViewContext ctx, Device device, DateTimeOffset now)
    {
        var t = ctx.Texts;
        var atOnce = Item(t[TextKeys.PauseNow], null, () => ctx.Actions.PauseDevice(device.Name, PauseMode.Now));
        if (device.ExtensionAt(now) is { } e)
            ToolTipService.SetToolTip(atOnce, string.Format(t.Culture, t[TextKeys.PauseEndsExtension], t.TimeOfDay(e.Until)));
        yield return atOnce;
        yield return Item(t[TextKeys.PauseAfterJob], null, () => ctx.Actions.PauseDevice(device.Name, PauseMode.AfterJob));
    }

    private static MenuFlyoutItem Item(string text, string? glyph, Action action)
    {
        var item = new MenuFlyoutItem { Text = text };
        if (glyph is not null) item.Icon = new FontIcon { Glyph = glyph };
        item.Click += (_, _) => action();
        return item;
    }
}
