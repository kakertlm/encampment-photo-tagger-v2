# Encampment Photo Tagger

Tags, renames and copies a day's encampment photos so they are ready for SmugMug.
The 2026 Texas Wing Winter Encampment details are built in. Add the photographers under Event Configuration.

## Using it
1. Run `EncampmentPhotoTagger.exe`. If Windows says it is from an unknown publisher, choose More info, then Run anyway.
2. Open the folder of photos, then choose the photographer and the day on the left.
3. Press N to select the next untagged group, then a number key for the activity. Repeat. Tagged photos get a green outline and flag.
4. Press Save. Only tagged photos are copied, into a "Tagged Photos" folder inside the one you opened. The originals stay where they are. Upload what is in that folder.

An activity, a flight or group, or a tag you type counts as tagged. Keywords that were already in the file don't, unless they match an activity, flight or group. If you untag or skip a photo after saving it, the next save removes its copy.

| Key | Does |
| --- | --- |
| N | Select the untagged photos in the next group |
| 1 to 9, 0 | Activity tag on or off |
| Shift + 1 to 9 | Flight or group tag on or off |
| C | Write a caption (Esc when done) |
| X | Skip the photo, so it isn't copied |
| Enter | Large view |
| Arrow keys, Ctrl+A, Ctrl+Z, Ctrl+S | Move, select all, undo, save copies |

File numbers use the camera's last four digits. Photos without a camera number, or whose number is already used, take the next free one from 0001.

Settings are kept in `%AppData%\EncampmentPhotoTagger`. Delete that folder to start over.

## Days
Event Configuration has the list of days, one per line in date order: a code for file names, then a name. D0 is arrival day, and SD1 to SD3 are the staff days before it. Set the arrival date and each photo gets its day from the date it was taken, or pick the day on the left. Several days can share a code: give each its own line with the same code.

If the camera recorded no date, select the photos and enter a rough date and time. It is used for sorting and the day, and becomes "Date taken" in the copies. A camera date is never changed.

## Faster saves
You can keep tagging while a save runs. Copy photos from the memory card to the computer first; saving on a card or USB stick is much slower.

## What gets written
| Cheat sheet | Fields |
| --- | --- |
| Title | XMP Title, IPTC Headline and Object Name, Windows Title |
| Subject | Windows Subject |
| Tags | XMP Subject, IPTC Keywords, Windows Tags |
| Comments | Windows Comments, EXIF User Comment, IPTC Location |
| Authors | XMP Creator, IPTC By-line, EXIF Artist, Windows Authors |
| Copyright | XMP Rights, IPTC and EXIF Copyright |
| Caption | XMP Description, IPTC Caption, EXIF Image Description |

PNG and HEIC files get the XMP and EXIF fields only.

## Building
`go test .` (set `EXIFTOOL` and `SAMPLES` to also compare the fast JPEG writer with ExifTool), then `GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o EncampmentPhotoTagger.exe .`

`preset.json` holds the built-in details. `assets/exiftool-win64.zip` is the unmodified Windows build of ExifTool 13.71 by Phil Harvey (exiftool.org), with `exiftool(-k).exe` renamed to `exiftool.exe`.
