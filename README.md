# Encampment Photo Tagger

Tags, renames and copies encampment photos so they are ready for SmugMug. There are two versions with the same screens:

| Folder | What it is | Needs |
| --- | --- | --- |
| [`web/`](web/) | One HTML file that runs in Chrome, including on Chromebooks | [Node.js](https://nodejs.org) |
| [`windows-app/`](windows-app/) | The Windows app, a single `.exe` | [Go](https://go.dev/dl/) |

## Photographer names
The roster is left out of this repository because it has cadets' names in it. `photographers` in both `preset.json` files is empty, so each new install starts with no photographers. Add them in the app under Event Configuration, one per line, such as `P1 Cadet Jane Doe`.

While this repository is public, don't commit names to `preset.json`.

## Event configurations
Event Configuration has Export and Import buttons for moving an event's setup between computers. The same file works in both versions. It includes the photographers' names, so share it privately; `.gitignore` keeps files with the exported name out of this repository.

## Event profiles
Profiles are ready-made setups to choose from in Event Configuration. They leave out the photographers, year and arrival date, which are filled in for each event. To add one:

1. In the app, fill in Event Configuration and press Export as profile.
2. Move the file into `profiles/` and rename it to what the list should show, such as `Summer Encampment.json`.
3. Build the web version, which also updates `windows-app/ui/profiles.json`. Then build the Windows app.

The build stops if a profile is damaged or contains photographers. Don't edit `windows-app/ui/profiles.json` by hand. A profile can also be used without a rebuild, through Import.

## Web version
Edit the files in `web/`, then build and open the result in Chrome:

```
cd web
node build.mjs EncampmentPhotoTagger-web-trial.html
```

## Windows app
GitHub builds the `.exe` and the web version on every push. To download them, open the latest run under the repository's Actions tab and look under Artifacts.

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
