# Portrait credits

Hero and skin portraits come from [Rivalskins](https://rivalskins.com/). Cratebug matches them to mods using the [community character ID table](https://github.com/donutman07/MarvelRivalsCharacterIDs).

To fetch missing portraits, install ImageMagick and run `go run ./cmd/portraits` from the project root. Add `-force` to replace existing images. The tool saves each portrait as a WebP file named after its hero or skin ID.
