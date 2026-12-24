# pubsub

The `pubsub` package is an in-process publish/subscribe hub: subscriptions
receive the messages published on the topics their pattern matches, `*`
matching one segment and a trailing `**` one or more. Delivery is
asynchronous, each subscription handling its messages one at a time in
publication order, on a goroutine of its own. The `pubsub` bundle, a core
bundle registered by `app.New`, provides a `flam.IPubSub[string, string]`
shared by the application; `pubsub.New` makes hubs of any id and message
types.

| Folder | What it shows | Needs |
|---|---|---|
| [basics](basics) | the hub of the container: exact, `*` and `**` patterns, publishing, unsubscribing, ordered delivery, closing with the application | nothing |
| [typed](typed) | a hub of your own types provided to the container; handler errors, panics and messages whose context ended reported to the error callback; the errors of the methods (`errors.Is` with the sentinels); `Close` refused from a handler, methods failing once closed | nothing |
