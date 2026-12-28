package main

import (
	"fmt"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// alreadyRunningText is the one sentence a second start says when another
// Spectra holds the data folder (datalock). Commands print it on stderr and
// exit non-zero; the app shows it in a dialog.
const alreadyRunningText = "Spectra is already running. Close it, then try again."

// refuseSecondCommand is the command-side answer to a held data folder:
// the sentence on stderr, exit code 1, nothing written.
func refuseSecondCommand() {
	fmt.Fprintln(os.Stderr, alreadyRunningText)
	os.Exit(1)
}

// runHeldWindow is the app-side answer to a held data folder. The second
// window shows the sentence in a native message dialog and ends; it never
// opens the library, the prefs or any file in the data folder, so the first
// window is untouched. The dialog is the way the user sees it; there is no
// log-only refusal.
func runHeldWindow() error {
	app := application.New(application.Options{
		Name:        appName,
		Description: "A powerful, feature-rich CS2 demo viewer and match analysis toolkit.",
	})
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		d := app.Dialog.Warning().
			SetTitle("Spectra").
			SetMessage(alreadyRunningText)
		ok := d.AddButton("OK")
		ok.OnClick(func() { app.Quit() })
		ok.SetAsDefault()
		d.Show()
	})
	return app.Run()
}

// commandMode reports whether the parsed flags ask for a headless command
// rather than the app window.
func commandMode(o cliOptions) bool {
	return o.exportData != "" || o.importData != "" || o.doExtract ||
		o.render != "" || o.importPath != ""
}
