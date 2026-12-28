# Encampment Photo Tagger, web trial

One file, `EncampmentPhotoTagger-web-trial.html`, that runs in Chrome on a Chromebook, Windows PC or Mac. There is nothing to install and no web address.

## Trying it on a Chromebook
1. Get the file onto the Chromebook (Google Drive works) and copy it into Downloads.
2. Put the photos in a folder of their own, such as Downloads/Day 2. Chrome won't open Downloads itself.
3. Double-click the file in the Files app so it opens in Chrome.
4. Press Open folder, choose the photo folder, then press Allow when Chrome asks to edit files.
5. Choose the photographer and day, tag, and press Save. Copies of the tagged photos appear in "Tagged Photos" inside the photo folder.

Tagging, file names and the fields written follow the Windows app, and so do its keyboard shortcuts.

## Differences from the Windows app
- JPG photos only. PNG, TIFF and HEIC files are left alone.
- Photos captioned by a few older desktop programs are refused with a reason; the Windows app can save them.
- Copies get today's file date. Date taken inside the photo is kept.
- Work is remembered in Chrome on that device. Clearing Chrome's browsing data forgets it.

## Privacy
Photos stay on the device: the page's security policy blocks it from contacting any server. The roster in this repository is empty. If you add names to `preset.json`, share the built file privately, and build with `--no-roster` for a copy at a web address.

## Building
`node build.mjs EncampmentPhotoTagger-web-trial.html [--no-roster]`

`jpeg.js` reads and writes photo details, `backend.js` replaces the Windows app's Go code, and `app.js`, `index.html` and `style.css` are the Windows app's screens with small changes.
