# ShieldFlow Ad Blocker (Go + Manifest V3)

A cross-browser ad and YouTube video ad blocker for **Chrome/Edge/Brave** and **Firefox**, powered by a **Go** filter-list compiler, PNG icon generator, and packaging CLI.

## Project Structure

- `main.go` — Go CLI (`build`, `validate`, `add-rule`)
- `internal/rules/` — EasyList/hosts filter-list compiler to Manifest V3 `declarativeNetRequest` JSON
- `internal/builder/` — Cross-browser manifest generator, PNG icon renderer, and `.zip`/`.xpi` packager
- `lists/` — Human-readable filter lists (`general.txt`, `youtube.txt`, `custom.txt`)
- `extension/` — Runtime browser extension files (background worker, YouTube player/DOM blockers, cosmetic CSS, popup UI)
- `dist/chrome/` & `dist/firefox/` — Built extension bundles ready to load

## Build & Test with Go

```bash
# Run unit tests
go test ./...

# Validate filter lists
go run . validate

# Build unpacked Chrome & Firefox bundles into dist/
go run . build

# Build unpacked bundles + .zip / .xpi archives
go run . build -zip

# Add a custom rule and rebuild
go run . add-rule "||tracker.example.com^"
go run . build
```

## Load in Browsers

### Chrome / Edge / Brave
1. Open `chrome://extensions` (or `edge://extensions` / `brave://extensions`).
2. Enable **Developer mode**.
3. Click **Load unpacked** and select `/home/priomondi/ad-blocker/dist/chrome`.

### Firefox (128+)
1. Open `about:debugging#/runtime/this-firefox`.
2. Click **Load Temporary Add-on...**.
3. Select `/home/priomondi/ad-blocker/dist/firefox/manifest.json`.
