# Building the PTZ Deck Lite desktop app

Run the commands below from the repository root (the directory containing `go.mod`).
Use Go 1.27 or later. The build uses the Wails version pinned in `go.mod` and embeds
the desktop HTML, CSS, JavaScript, and shared editor assets in the executable.
Windows needs the Microsoft Edge WebView2 Runtime to display the desktop window.

## Build for Windows x64

On x64 Windows, run the following in PowerShell.

```powershell
go build -tags production -ldflags "-s -w -H windowsgui" -o ./build/PTZ-Deck-Lite.exe ./cmd/desktop
```

This produces `build/PTZ-Deck-Lite.exe` with the application icon and version
information. The `windowsgui` flag lets the desktop app launch without a console
window. Launch the build from PowerShell.

```powershell
.\build\PTZ-Deck-Lite.exe
```

## Run and test during development

```powershell
go run ./cmd/desktop
```

In VS Code, you can also select **PTZ Deck Lite (desktop)** and press **F5**.
On Windows, closing the window hides it in the system tray. Choose **Quit** from
the tray menu to stop the running instance.

Run the repository tests from the same directory.

```powershell
go test ./...
```

## Cross-compile from Linux

```sh
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -tags production -ldflags '-s -w -H windowsgui' -o ./build/PTZ-Deck-Lite.exe ./cmd/desktop
```
