# migration examples

The migration feature applies and reverts the migrations of a database:
the application provides its migrations, written in Go or as SQL files, in
a container group, and a migrator applies those of its group to the
database of its connection, in the order of their dependencies, recording
the ones applied in the `__migrations` table. The migrations may be
applied when the application boots, their progress reported by logger
adaptors.

| Folder | What it shows | Needs |
|---|---|---|
| [basics](basics) | migrations in Go, migrators and their groups, List, Up, UpAll, Down, DownAll, a failing and an irreversible migration, the record table | nothing |
| [files](files) | migrations of SQL files rendered as templates for the dialect (serial, postgres, resetSequence), an fs.FS of files, a missing file | nothing |
| [dependencies](dependencies) | migrations of several features ordered by their dependencies, migrator defaults, unknown dependencies, cycles and duplicate ids | nothing |
| [boot](boot) | migrations applied at boot, the standard logger adaptor writing to a console log stream, a logger adaptor written by the program | nothing |
