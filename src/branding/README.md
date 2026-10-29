# Application icon

`chatmark-app-icon.png` is the canonical artwork. It already contains the rounded tile and transparent corners; preserve its alpha channel when generating application assets.

Generate fresh assets with the project's Tauri CLI:

```sh
cd src
node node_modules/@tauri-apps/cli/tauri.js icon branding/chatmark-app-icon.png --output /tmp/chatmark-icons
```

Copy the desktop PNG sizes, `icon.icns` and `icon.ico` into `src-tauri/icons/`. The 1024-pixel `icons/app-icon.png` is a resized copy of the same transparent source. Generating from an opaque RGB copy makes the macOS icon square again.
