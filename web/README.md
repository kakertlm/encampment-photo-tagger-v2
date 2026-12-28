# Web version

One HTML file that runs in Chrome on a Chromebook, Mac or Windows PC, with nothing to install. The [main README](../README.md) explains how to get it and use it.

## On a Chromebook
1. Copy the HTML file into Downloads. Google Drive is an easy way to get it there.
2. Put the photos in a folder of their own, such as `Downloads/Day 2`. Chrome won't open Downloads itself.
3. Double-click the HTML file in the Files app.
4. Press **Open folder**, choose the photo folder, then press **Allow** when Chrome asks to edit files.

## Differences from the Windows app
- It handles JPG photos only and leaves other files alone.
- It refuses photos captioned by a few older desktop programs and says why. The Windows app can save them.
- Copies get today's file date. The date taken, inside the photo, is kept.
- Settings and tags are remembered in Chrome on that device. Clearing Chrome's browsing data forgets them.

## Privacy
Photos stay on the device. The page's security policy blocks it from contacting any server.

## Build
Install [Node.js](https://nodejs.org), then run this and open the result in Chrome:

```
cd web
node build.mjs EncampmentPhotoTagger-web-trial.html
```

`index.html` is only a template, so opening it directly won't work.

If you add photographers to your own copy of `preset.json`, they are built into the file, so share it privately. Add `--no-roster` to the build command to leave them out.

| File | Does |
| --- | --- |
| `app.js`, `index.html`, `style.css` | The screens |
| `backend.js` | Opens folders, remembers work, and names and saves copies |
| `jpeg.js` | Reads and writes the details inside photos |
| `preset.json` | The event details a new install starts with |
| `build.mjs` | Packs everything, including the profiles, into one file |
