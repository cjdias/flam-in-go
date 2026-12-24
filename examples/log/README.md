# log examples

The logger of flam (`flam.ILogger`, also an `flam.IContextLogger`) is a
core bundle, registered by `app.New`. It keeps the entries it is given,
either signaled on a channel or broadcast to every stream, until it is
flushed, periodically by default, then writes them to its **streams**:
console, file, rotating file, syslog and OTLP, each keeping the entries of
its level and channels and writing them with a **serializer** (stringify
text lines or JSON lines). Streams and serializers are described by the
configuration at `flam.log.streams` and `flam.log.serializers`, and
created when the application boots.

| Folder | What it shows | Needs |
|---|---|---|
| [console](console) | console streams, stream levels, channels, Signal vs Broadcast, stdout vs stderr, `LogLevel.From`, changing and removing streams at run time | nothing |
| [serializers](serializers) | stringify and json serializers side by side, a serializer with a custom timestamp layout, nested contexts, errors, quoting | nothing |
| [files](files) | file and rotating file streams on a local disk restricted to a directory, file mode, daily files and `max_files` | a temporary directory |
| [context](context) | `IContextLogger` with a custom context extractor, `max_entries` and the dropped warning, a stream of the program stored in the factory, turning the periodic flusher on at run time | nothing |
| [slog](slog) | the `slogbridge` bundle as the default `log/slog` logger, attributes and groups, level mapping, a handler built directly with a run time level | nothing |
| [syslog](syslog) | the syslog stream sending to a daemon over UDP, facility, tag and priorities (not built on windows and plan9) | nothing: a local UDP socket stands for the daemon |
| [otlp](otlp) | the OTLP/HTTP stream exporting records to a collector, service name, headers, export on close | nothing: a local HTTP server stands for the collector |
