# command examples

The command line feature: an application runs the command named by the
first argument of its command line, in place of its long running
processes, such as `app migrate up` or `app help`.

| Example | Shows |
|---|---|
| [custom](custom) | writing commands and providing them in `command.CommandGroup`, the built-in `help`, selecting a command and its arguments (set at `command.ArgsConfigPath` instead of `os.Args`), capturing the output through `command.OutputName`, the errors of a command and of an unknown name, and the application running its watchdog processes when no command is named |
| [migrate](migrate) | the ready-made `migrate` command (`status`, `up`, `down`) applying Go and SQL file migrations to a SQLite database in a temporary directory |

```
go run ./examples/command/custom
go run ./examples/command/migrate
```

Neither needs an external service.
