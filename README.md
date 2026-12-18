# Skyrim Loading Screen Maker

Turn a folder of screenshots or artwork into a SSE loading screen mod, ready to install with Mod Organizer 2 or Vortex.

![The app with six images loaded and the preview showing one of them](docs/screenshot.png)

## Features

- **One image, one loading screen.** Open a folder, tick the images you want and press Build. The tool writes the textures, meshes and plugin for you.
- **Live preview.** See each image framed the way it will appear in game, at your monitor's aspect ratio, with its text.
- **Loading screen text.** Write text for each screen, or apply one line to every screen at once. Text in a `.txt` file next to an image is picked up automatically.
- **Fit, fill or stretch.** Keep the whole image with black bars, cover the screen and crop the edges, or stretch it.
- **Any monitor shape.** 16:9, 16:10, 21:9, 32:9, 4:3 or a custom ratio.
- **Light plugin.** The plugin is ESL-flagged by default, so it doesn't use a load order slot. Up to 1024 screens fit in one plugin.
- **Choose the plugin's file name**, separately from the mod name.
- **Replaces vanilla screens.** Your screens are shown instead of the vanilla ones (on by default, can be turned off).
- **Ready-to-install zip** for your mod manager.
- **Single file, nothing to install.** One small `.exe` with no Python, .NET or other runtime to download.

Supported images: PNG, JPG, WebP, BMP, TGA, TIFF and GIF.

## Requirements

- Windows 10 or 11, 64-bit.
- Skyrim Special Edition or Anniversary Edition. No SKSE or other mods needed.

## How to use

1. Download the latest zip from the [Releases](https://github.com/Tkingawesome/skyrim-loading-screen-maker/releases) page or the [Nexus Page] (https://www.nexusmods.com/games/skyrimspecialedition/mods/203711/) and unzip it anywhere.
2. Run `LoadingScreenMaker.exe`.
3. Click **Open folder** and choose the folder with your images.
4. Untick any images you don't want. Click an image to preview it and to give it text.
5. On the **Settings** tab, check the aspect ratio and give your mod a name.
6. Click **Build**.
7. Install the zip it creates with your mod manager, and enable the plugin.

To remove the screens, disable or uninstall the mod.

## Settings

| Setting | What it does |
| --- | --- |
| Mod name | Name of the zip. Inside it, meshes and textures go in a sub-folder with this name. |
| Plugin file name | File name of the plugin. Empty means `<mod name>.esp`. Type a name ending in `.esl` for an `.esl` file. |
| Aspect ratio | Your monitor's shape. The image is sized to fill it correctly. |
| Image fit | **Fit** keeps the whole image, **Fill** crops it to cover the screen, **Stretch** distorts it to the screen. |
| Maximum size | Texture size limit: 1K, 2K (default) or 4K. |
| Compression | BC1 makes small files. None is lossless but eight times larger. |
| Mipmaps | Keeps images smooth on screens smaller than the texture. On by default. |
| Show these instead of vanilla screens | On by default. Adds an always-true condition. The game prefers conditioned loading screens, so yours show up most of the time. Turn it off to mix yours in with the vanilla ones. |
| Show when loading a save from the main menu | Sets the record flag that lets a screen appear on the first load. |
| Light plugin | ESL-flags the plugin. Turn it off if you want a regular plugin. |
| Picture size, Move right, Move up | Fine-tune where the picture sits, if it doesn't line up in your game. Use **Build placement test** to measure (see below). |
| Menu camera field of view | Change only if another mod sets `fUIMistMenu_CameraFOV_G` (the game's value is 75). |

### Placement test

The picture's size and position were measured in game on a 16:9 screen at the default camera settings, and are calculated from that for other aspect ratios. If your game shows it too big, too small or off-centre (for example on an unusual screen, or because another mod changes the loading screen camera), measure it:

1. On the Settings tab, click **Build placement test** and install the `LoadingScreenPlacementTest` zip it creates.
2. Load a save. The loading screen shows a test picture with frames marked 70% to 130%.
3. Note which frame lines up with each screen edge, and where the centre cross is. If the 110% frame lines up with the edges, set **Picture size** to 100 ÷ 1.1 ≈ 91. If the cross is low, increase **Move up**.
4. Build the test again to check, then uninstall it and build your mod.

## What it creates

A single zip in the folder you choose, ready for your mod manager:

```
MyScreens.zip
├── MyScreens.esp               one STAT and one LSCR record per image
├── meshes/MyScreens/*.nif      a flat panel sized for your screen
└── textures/MyScreens/*.dds    BC1 (DXT1) or uncompressed, with mipmaps
```

## Troubleshooting

**Windows SmartScreen or my antivirus warns about the exe.** The exe isn't code-signed, and new unsigned programs often get this warning. The full source is in this repository, and every release is built by GitHub Actions from that source. The release lists SHA-256 checksums so you can check your download.

**The image looks too big, too small or off-centre.** Make sure the aspect ratio matches your monitor, then use the [placement test](#placement-test) to measure and correct it.

**I still see vanilla loading screens.** Check that **Show these instead of vanilla screens** is on (it is by default) and build again. Some locations have their own conditioned vanilla screens, so an occasional vanilla screen can still appear.

**I want my screens mixed in with the vanilla ones.** Turn off **Show these instead of vanilla screens** and build again.

**The text is in a different place than in the preview.** UI mods can move or restyle loading screen text. The preview follows the vanilla layout.

## Building from source

You need [Go](https://go.dev/dl/) 1.23 or newer. Dependencies are vendored, so no downloads are needed.

```sh
./build.sh               # Linux or macOS: writes dist/LoadingScreenMaker.exe (version from VERSION)
./build.sh dev           # runs the interface at http://127.0.0.1:8765 for development
```

```powershell
.\build.ps1                 # Windows
```

`go test ./...` runs the tests. The mesh test reads each generated file back using the nif.xml layout; the plugin test checks every record.

### How it's put together

- `internal/gen`: the engine. It reads images, writes DDS textures (with its own BC1 encoder), Skyrim SE NIF meshes and the ESP plugin.
- `internal/app`: a small web server on `127.0.0.1` that the interface talks to.
- `web/`: the interface (HTML, CSS, JavaScript), embedded in the exe.
- `main_windows.go`, `dialog_windows.go`: the window (WebView2), the dark title bar, and native Windows file dialogs.
- `tools/winres`: adds the icon, manifest and version info to the exe.

### Making a release

1. Put the new version number in `VERSION`, for example `1.1.0`.
2. Write the release text in `docs/release-notes/v1.1.0.md`.
3. Push to `main`.

GitHub Actions tests the code, builds the exe and creates a draft release with the zip and checksums. Later pushes update the draft, and drafts for older versions are deleted. The draft's text always comes from the release-notes file, so edit the text there. Review it under Releases on GitHub, then publish it. Publishing creates the `v1.1.0` tag, and a published release is never changed by later builds.

## Sources and credits

- I was inspired by [Easy Loading Screen Generator](https://www.nexusmods.com/skyrimspecialedition/mods/36556) by Jampi0n.

The file formats and game behaviour come from public documentation:

- Loading screen camera: the default `[Interface]` settings in `Skyrim.ini` (`fUIMistMenu_Camera…`), as listed in the [Step Mods INI guide](https://stepmodifications.org/wiki/Guide:Skyrim_INI/Interface), with the visible size measured from an in-game screenshot.
- Loading screen records and how the game picks a screen: UESP's [LSCR format page](https://en.uesp.net/wiki/Skyrim_Mod:Mod_File_Format/LSCR) and [Skyrim:Loading Screens](https://en.uesp.net/wiki/Skyrim:Loading_Screens).
- NIF mesh layout: the NifTools [nif.xml](https://github.com/niftools/nifxml) format description.
- Plugin record layouts: [xEdit](https://github.com/TES5Edit/TES5Edit)'s Skyrim definitions.

Libraries:

- [go-webview2](https://github.com/jchv/go-webview2) by jchv for the window.
- [winres](https://github.com/tc-hib/winres) by tc-hib for the exe resources.
- The Go team's `golang.org/x/image` and `golang.org/x/sys`.

## License

MIT. See [LICENSE](LICENSE).
