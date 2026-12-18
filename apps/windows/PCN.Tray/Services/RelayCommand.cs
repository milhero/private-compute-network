using System.Windows.Input;

namespace PCN.Tray.Services;

/// <summary>An always-enabled command that runs an action; used for the tray icon's clicks and menu.</summary>
internal sealed class RelayCommand(Action action) : ICommand
{
    public event EventHandler? CanExecuteChanged
    {
        add { }
        remove { }
    }

    public bool CanExecute(object? parameter) => true;

    public void Execute(object? parameter) => action();
}
