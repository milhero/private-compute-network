using PCN.Core.Display;

namespace PCN.Tray.Views;

/// <summary>The settings, in tabs.</summary>
internal sealed class SettingsScreen : Screen
{
    public SettingsScreen(ViewContext ctx) : base(ctx, ctx.Texts[TextKeys.Settings])
    {
    }
}
