# Encampment Photo Tagger

Go through a folder of event photos, tag the ones worth keeping, and save renamed copies ready for SmugMug. Your original photos are never changed.

There are two versions with the same screens:

| Version | Runs on | Photo types |
| --- | --- | --- |
| [Windows app](windows-app/) | Windows | JPG, PNG, TIFF, HEIC |
| [Web version](web/) | Chrome on a Chromebook, Mac or Windows PC | JPG |

## Get the app
1. Sign in to GitHub and open this repository's **Actions** tab.
2. Open the latest run with a green check.
3. Under **Artifacts**, download **EncampmentPhotoTagger-windows** or **EncampmentPhotoTagger-web**, then unzip it.
4. For Windows, run `EncampmentPhotoTagger.exe`. If Windows warns about an unknown publisher, choose **More info**, then **Run anyway**. For the web version, open the `.html` file in Chrome.

## Tag and save photos
1. The first time, press **Event Configuration** and check the event's details. Add the photographers, one per line, such as `P1 Cadet Jane Doe`.
2. Copy the photos from the memory card to a folder on the computer, then press **Open folder**.
3. Choose the photographer and the day on the left.
4. Select photos and tag them. Tagged photos get a green outline and a flag.
5. Press **Save**. Copies of the tagged photos go into a **Tagged Photos** folder inside the one you opened.
6. Upload that folder to SmugMug.

An activity, a flight or group, or a tag you type counts as tagged. Keywords already in the file don't, unless they match one of the event's activities, flights or groups. If you untag or skip a photo after saving it, the next save removes its copy.

You can keep tagging while a save runs.

### Keyboard shortcuts
| Key | Does |
| --- | --- |
| N | Select the untagged photos in the next group |
| 1 to 9, 0 | Activity tag on or off |
| Shift + 1 to 9 | Flight or group tag on or off |
| C | Write a caption (Esc when done) |
| X | Skip or include the photo |
| Enter | Large view |
| Arrow keys | Move between photos |
| Shift + arrow keys | Select a range |
| Ctrl + A | Select all |
| Ctrl + Z | Undo |
| Ctrl + S | Save tagged photos |

### Days and dates
Event Configuration lists the event's days in date order, one per line: a code for file names, then a name. `D0` is arrival day. Set the arrival date and each photo gets its day from the date it was taken, or choose the day on the left. Several days can share a code if each has its own line.

If the camera recorded no date, select the photo and enter a rough date and time. It becomes the date taken in the copy. A date recorded by the camera is never changed.

### File names
Copies are named with the year, event code, day, photographer and a number, such as `2026-TXWE-D1-P1-1234.jpg`. The number is the last four digits of the camera's file number. If there isn't one, or it's already used, the photo takes the next free number from 0001. Renaming can be turned off in Event Configuration.

## Set up an event
**Event Configuration** holds everything about an event: title, code, days, activities, flights, photographers and the details added to every photo.

- **Export and Import** move a setup between computers. The same file works in both versions. It includes the photographers' names, so share it privately.
- **Profiles** are ready-made setups, listed under **Start from a profile**. They leave out the photographers, year and arrival date, which you fill in for each event.

**App Settings** holds preferences for one computer, such as dark mode, the name of the folder for copies, and moving to the next photo after tagging. Exports don't include them. **Clear saved data**, also there, makes the computer forget all settings, names and tags. Use it when you finish on a shared computer.

## Keep names out of this repository
This repository is public and cadets' names must not be in it.

- Leave `photographers` empty in both `preset.json` files.
- Don't commit exported configurations. Git ignores files that start with `Event Configuration`, but not renamed ones.
- Profiles leave out the photographer list. Don't put names in other fields, such as the title or comments.

## Add a profile
1. In the app, fill in Event Configuration and press **Export as profile**.
2. Move the file into [`profiles/`](profiles/) and name it what the list should show, such as `Summer Encampment.json`.
3. Build the web version, which also updates `windows-app/ui/profiles.json`. Don't edit that file by hand.
4. Commit and push both files.

The build stops if a profile is damaged or lists photographers. To use a profile without a build, load it with **Import**.

## Change the code
Every push to GitHub tests and builds both versions. To build on your own computer, see the [web](web/README.md#build) and [Windows](windows-app/README.md#build) instructions.

The two versions have separate copies of the screens: `app.js`, `index.html` and `style.css` in `web/` and `windows-app/ui/`. Make each change in both.
