# watchdog examples

Programs showing the watchdog feature of flam: the kennel holding the long
running processes of an application, such as its servers and workers, and
running the active ones when the application runs, each under a watchdog
running it again when it panics. The flam REST and gRPC servers, the
scheduler, the job workers and the outbox relays are processes of the
kennel; an application adds its own in the `flam.watchdog.processes`
group, or with the `Add` method of the kennel.

None needs an external service, and each ends on its own: the processes
end, or the example closes the kennel, or sends itself the SIGTERM a
Kubernetes node would send.

| Example | Shows |
|---|---|
| [kennel](kennel) | processes provided in the process group and configured by id (`active`, `logger`), a process added at run time, `Activate`/`Deactivate`, the standard logger adaptor writing to a console log stream, and the run returning the errors of the processes joined |
| [restart](restart) | a panicking process restarted after a delay doubling up to `restart_max_delay`, a process returning an error not being restarted, a process panicking forever stopped by closing the kennel, and a logger adaptor driver written by the application, provided in the logger creator group |
| [shutdown](shutdown) | the graceful shutdown of an HTTP server process on SIGTERM: the kennel drains for `drain_delay`, its `IsDraining` failing the readiness probe while the server keeps serving, then closes the server and ends the run |

Run them from the root of the repository:

```
go run ./examples/watchdog/kennel
go run ./examples/watchdog/restart
go run ./examples/watchdog/shutdown
```
