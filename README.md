<p align="center">
  <img src="assets/cratebug-icon.png" alt="Cratebug logo" width="96" height="96">
</p>

<h1 align="center">Cratebug</h1>

<p align="center">
  Cratebug is a Windows mod manager for Marvel Rivals. It lets you install mods from archives or Nexus Mods, sort them into folders, check for file conflicts, and flip them on or off without digging through <code>~mods</code> by hand.
</p>

<p align="center">
  <img src="assets/library-preview.png" alt="Cratebug library view showing Marvel Rivals mods, folders, and conflict details" width="900">
</p>

## Get started

Download the latest release from [GitHub Releases](https://github.com/mewclouds/cratebug/releases/latest).

- Run the installer if you want the easy setup. It installs Cratebug alongside Pakvals and offers to install the .NET 10 x64 runtime if your PC does not have it yet.
- Unzip the portable build if you prefer no installer. Keep `Pakvals.exe` and its supporting files next to `cratebug.exe`, and install the [.NET 10 x64 runtime](https://dotnet.microsoft.com/download/dotnet/10.0) so Cratebug can inspect mods and check conflicts. Without Pakvals, Cratebug lists mods by file name.

Open Settings, go to Library, and choose Steam or Epic to find your `~mods` folder automatically. You can also click Browse… to pick a folder yourself.

## Install and manage mods

Close Marvel Rivals before you change your mod library. Click Install mods…, or drag files straight onto the window. Cratebug reads loose `.pak` files, keeping any matching `.utoc` and `.ucas` files from the same folder. It also extracts `.zip`, `.7z`, `.rar`, `.tar`, `.tar.gz`, `.tgz`, `.tar.bz2`, `.tbz2`, `.tar.xz`, `.txz`, `.tar.zst`, and `.tzst` archives.

Before Cratebug writes anything, it opens a review dialog. There you can pick which mods to install, rename them, choose a folder for each mod, and explicitly replace an older copy if you want. Cratebug copies the files into your library and leaves the originals alone.

Once mods are in your library, you can organize them however you like.

- Flip a mod on or off from its row switch. That is the only change that runs right away without a review step.
- Group mods in nested folders with drag and drop, add tags, press `Ctrl+K` to search, and filter or sort the list.
- Right-click any mod to edit, disable, delete, or open it in File Explorer. Select multiple mods to edit them together.
- Cratebug matches hero and skin portraits automatically when Pakvals inspects a mod, and puts a lock badge on encrypted containers.

## Install from Nexus Mods

Open Settings, go to Nexus, and paste your personal Nexus Mods API key. Windows encrypts the key for your account and keeps it on this PC only. Turn on Open Nexus downloads in Cratebug to register `nxm://` links for Marvel Rivals. If another app already handles those links, Cratebug remembers it and restores it if you turn the setting off or uninstall.

Click Mod Manager Download on a Nexus Mods page to open the download dialog in Cratebug. Confirming sends the archive through the same install review as a local file. Premium accounts download through the API. Free accounts use the signed link your browser passes to Cratebug.

## Conflicts and load priority

The Conflicts page lists enabled mods that touch the same game files. Select a mod to see the shared paths in the right panel. When two mods collide at the same priority, change one mod's load priority or disable it.

## Deleting and recovery

Reviewed deletions go to the Windows Recycle Bin. You can also turn on a 3-second wait before Delete unlocks in Settings under Safety. If you delete a mod by mistake, restore it from the Recycle Bin.

## Themes

Open Settings and go to Appearance to switch between Dark, Light, and System modes. You can pick Material Accent You with Moss, Honey, Sky, or Lavender, or use the original Cratebug look. Seasonal surprises are on by default and swap in holiday and seasonal themes based on your local date. Turn them off there whenever you want.

## More info

Cratebug is licensed under the [MIT License](LICENSE). The bundled Pakvals worker is GPL-3.0, and its license files ship next to the app. You can also read how to [build from source](GETTING_STARTED.md), how [themes](THEMES.md) work, and where the [hero portraits](assets/CREDITS.md) come from.
