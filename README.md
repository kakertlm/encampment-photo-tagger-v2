# Encampment Photo Tagger

Tags, renames and copies encampment photos so they are ready for SmugMug. There are two versions with the same screens:

| Folder | What it is | Needs |
| --- | --- | --- |
| [`web/`](web/) | One HTML file that runs in Chrome, including on Chromebooks | [Node.js](https://nodejs.org) |
| [`windows-app/`](windows-app/) | The Windows app, a single `.exe` | [Go](https://go.dev/dl/) |

## Photographer names
The roster is left out of this repository because it has cadets' names in it. `photographers` in both `preset.json` files is empty, so each new install starts with no photographers. Add them in the app under Encampment details, one per line, such as `P1 Cadet Jane Doe`.

While this repository is public, don't commit names to `preset.json`.

## Web version
Edit the files in `web/`, then build and open the result in Chrome:

```
cd web
node build.mjs EncampmentPhotoTagger-web-trial.html
```

## Windows app
The `.exe` can be built on Windows, a Mac or Linux. On a Mac or Linux:

```
cd windows-app
go test .
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o EncampmentPhotoTagger.exe .
```

In PowerShell on Windows, the last line is:

```
go build -trimpath -ldflags "-s -w -H windowsgui" -o EncampmentPhotoTagger.exe .
```

The screens are in `windows-app/ui/`. `web/app.js`, `web/index.html` and `web/style.css` are separate copies with small changes, so a change to one version has to be made in the other too.
