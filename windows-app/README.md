# Windows app

A single `.exe` for Windows. The [main README](../README.md) explains how to get it and use it.

It opens in its own Edge or Chrome window. Settings and tags are kept in `%AppData%\EncampmentPhotoTagger`. To start over, use **Clear saved data** in App Settings.

Saving to a memory card or USB stick is much slower than saving to the computer.

## What gets written
| Detail | Fields in the photo |
| --- | --- |
| Title | XMP Title, IPTC Headline and Object Name, Windows Title |
| Subject | Windows Subject |
| Tags | XMP Subject, IPTC Keywords, Windows Tags |
| Comments | Windows Comments, EXIF User Comment, IPTC Location |
| Authors | XMP Creator, IPTC By-line, EXIF Artist, Windows Authors |
| Copyright | XMP Rights, IPTC and EXIF Copyright |
| Caption | XMP Description, IPTC Caption, EXIF Image Description |

PNG and HEIC files get the XMP and EXIF fields only. The web version writes the same fields to JPGs.

If a JPG's camera details are too damaged for ExifTool, the copy leaves out the parts that can't be read.

## Build
Install [Go](https://go.dev/dl/). In PowerShell on Windows:

```
cd windows-app
go test .
go build -trimpath -ldflags "-s -w -H windowsgui" -o EncampmentPhotoTagger.exe .
```

On a Mac or Linux, the last line is:

```
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o EncampmentPhotoTagger.exe .
```

Some tests need ExifTool. On Windows they use the bundled copy. On a Mac or Linux, install ExifTool or set `EXIFTOOL` to its path. To also compare the fast JPEG writer with ExifTool, set `EXIFTOOL`, and set `SAMPLES` to a folder of JPGs.

`preset.json` holds the event details a new install starts with. `assets/exiftool-win64.zip` is the unmodified Windows build of ExifTool 13.71 by Phil Harvey ([exiftool.org](https://exiftool.org)), with `exiftool(-k).exe` renamed to `exiftool.exe`.
