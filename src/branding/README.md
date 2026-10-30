# Application icon

`AppIcon.icon` is the macOS Icon Composer source. Its solid dark background fills the system enclosure, so macOS does not synthesize a white plate around the artwork. The artwork is an unchanged copy of the existing 1024-pixel icon. Edit the composition with Icon Composer; it disables additional glass and translucency on the artwork itself.

`npm run build` compiles this source with Xcode's `actool` on macOS. The preparation script caches results by artwork, composition, script and Xcode version, and rebuilds missing generated files. `Assets.car` and the pre-Tahoe fallback `AppIcon.icns` are generated under the ignored `src-tauri/resources/app-icon/` directory and copied into the signed application. `CFBundleIconName` selects the native catalog. Building the macOS bundle requires Xcode with Icon Composer support.

## Legacy and other desktop formats

`chatmark-app-icon.png` is the canonical artwork. It already contains the rounded tile and transparent corners; preserve its alpha channel when generating application assets.

Generate fresh assets with the project's Tauri CLI:

```sh
cd src
node node_modules/@tauri-apps/cli/tauri.js icon branding/chatmark-app-icon.png --output /tmp/chatmark-icons
```

Copy the desktop PNG sizes, `icon.icns` and `icon.ico` into `src-tauri/icons/`. The 1024-pixel `icons/app-icon.png` is a resized copy of the same transparent source. Generating from an opaque RGB copy makes the macOS icon square again.
