# lock examples

The lock feature provides distributed locks: a locker acquires locks on
string keys, each held under a random token for a ttl, refreshed while its
holder lives, and carrying a fencing token increasing with each
acquisition. The memory locker excludes the goroutines of a process; the
redis locker excludes the instances of an application sharing a Redis
server. The `lock/leader` package builds a leader election on a locker, run
by the watchdog.

| Folder | What it shows | Needs |
|---|---|---|
| [memory](memory) | configuring a memory locker, TryAcquire and Acquire, contention between goroutines, giving up with a context deadline, release, the errors of the lockers | nothing |
| [redis](redis) | redis lockers of two instances sharing a server (miniredis), how the locks and fences are stored, a lock lost on the server, storage failures | nothing |
| [fencing](fencing) | a holder stalling past its ttl, another taking the lock, and the resource refusing the stale write thanks to the fence | nothing |
| [refresh](refresh) | the ttl of the locks, automatic and manual refresh, a lock expiring, a long work cancelled when its lock is lost | nothing |
| [leader](leader) | a leader election between two processes run by the watchdog, the fence of the leadership, failover when the leader stops | nothing |
