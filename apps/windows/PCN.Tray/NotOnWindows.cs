// Compiled only when the project is built elsewhere than on Windows, where the XAML compiler
// cannot run (see PCN.Tray.csproj). It stands in for the code the XAML compiler writes for
// App.xaml, so the rest of the C# can still be checked. Builds made this way do not run.
namespace PCN.Tray;

public partial class App
{
    private void InitializeComponent()
    {
    }
}
