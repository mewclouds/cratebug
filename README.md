# Cratebug

Cratebug manages Marvel Rivals mods on Windows. You can organize mods in folders, change their load priority and check for conflicts.

## Set up your library

1. Install the [.NET 10 x64 runtime](https://dotnet.microsoft.com/download/dotnet/10.0) for Pakvals.
2. Keep `Pakvals.exe` and its supporting files beside Cratebug.
3. Open Settings, select Library and click Browse to choose your mod folder.

## Install mods

Close Marvel Rivals before changing mods. Click **Install mods…** and choose a ZIP or a `.pak` file. Keep any matching `.utoc` and `.ucas` files in the same folder.

Review the list and click **Install**. Cratebug copies the files into your library and leaves the originals alone. It skips incomplete mods and names already in use in the destination folder.

## Install from Nexus Mods

Paste your personal Nexus Mods API key in Settings under Nexus, and turn on **Open Nexus downloads in Cratebug**. The key is stored only on this machine. Then click **Mod Manager Download** on a Nexus Mods page: Cratebug opens the download dialog, and confirming runs the same install review as a local file. Premium accounts download through the API; free accounts use the signed link your browser hands to Cratebug.

Right-click a mod to edit, disable or delete it. Select several mods to change them together.

## Conflicts

The Conflicts page lists enabled mods that change the same game files. If two mods have the same priority, change one mod's priority or disable it.

## Recover deleted files

Cratebug saves a copy in `%LOCALAPPDATA%\Cratebug\recovered` before deleting files. To restore a mod, copy its files back into your mod folder.

[Build from source](GETTING_STARTED.md) · [Portrait credits](assets/CREDITS.md)
