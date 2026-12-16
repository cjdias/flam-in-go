package brokers

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/broker"
	brokernats "github.com/cjdias/flam-in-go/pkg/flam/broker/brokers/nats"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/tests/flam/testutil"
)

// natsServer returns an embedded NATS server, with JetStream, listening on
// a random port, configured by the configure function, when not nil, and
// shut down at the end of the test.
func natsServer(t *testing.T, configure func(o *server.Options)) *server.Server {
	t.Helper()
	opts := &server.Options{
		Host:      "127.0.0.1",
		Port:      server.RANDOM_PORT,
		NoLog:     true,
		NoSigs:    true,
		JetStream: true,
		StoreDir:  t.TempDir(),
	}
	if configure != nil {
		configure(opts)
	}
	s, err := server.NewServer(opts)
	testutil.NoError(t, err)
	s.Start()
	if !s.ReadyForConnections(timeout) {
		t.Fatal("the nats server did not start")
	}
	t.Cleanup(s.Shutdown)
	return s
}

// natsBroker returns the NATS broker "main" of the fields, connected to
// the server.
func natsBroker(t *testing.T, s *server.Server, fields container.Bag) flam.IBroker {
	t.Helper()
	fields[brokernats.ConfigFieldURL] = s.ClientURL()
	return mustCreate(t, brokernats.Driver, fields, nil)
}

func Test_Nats_Declarations(t *testing.T) {
	t.Run("should have its id", func(t *testing.T) {
		testutil.Equal(t, "Id()", brokernats.NewBundle().Id(), "flam.broker.brokers.nats")
	})

	t.Run("should provide the default configuration", func(t *testing.T) {
		bag := container.Bag{}
		testutil.NoError(t, brokernats.NewBundle().(flam.IConfigurableBundle).Config(bag))
		for _, c := range []struct {
			path string
			want any
		}{
			{brokernats.DefaultURLConfigPath, "nats://127.0.0.1:4222"},
			{brokernats.DefaultConnectTimeoutConfigPath, "2s"},
			{brokernats.DefaultReconnectWaitConfigPath, "2s"},
			{brokernats.DefaultMaxReconnectsConfigPath, 60},
			{brokernats.DefaultJetStreamConfigPath, false},
			{brokernats.DefaultAckWaitConfigPath, "30s"},
			{brokernats.DefaultMaxDeliverConfigPath, -1},
			{brokernats.DefaultRetryBackoffConfigPath, "1s"},
		} {
			testutil.Equal(t, c.path, bag.Get(c.path), c.want)
		}
	})

	t.Run("should fail to provide the defaults over a scalar flam entry", func(t *testing.T) {
		if err := brokernats.NewBundle().(flam.IConfigurableBundle).Config(container.Bag{"flam": "scalar"}); err == nil {
			t.Fatal("Config() did not fail")
		}
	})

	t.Run("should declare the constants", func(t *testing.T) {
		for _, pair := range [][2]string{
			{brokernats.Driver, "flam.broker.brokers.driver.nats"},
			{brokernats.ConfigFieldURL, "url"},
			{brokernats.ConfigFieldName, "name"},
			{brokernats.ConfigFieldToken, "token"},
			{brokernats.ConfigFieldUser, "user"},
			{brokernats.ConfigFieldPassword, "password"},
			{brokernats.ConfigFieldCredentials, "credentials"},
			{brokernats.ConfigFieldConnectTimeout, "connect_timeout"},
			{brokernats.ConfigFieldReconnectWait, "reconnect_wait"},
			{brokernats.ConfigFieldMaxReconnects, "max_reconnects"},
			{brokernats.ConfigFieldQueue, "queue"},
			{brokernats.ConfigFieldJetStream, "jetstream"},
			{brokernats.ConfigFieldStream, "stream"},
			{brokernats.ConfigFieldSubjects, "subjects"},
			{brokernats.ConfigFieldDurable, "durable"},
			{brokernats.ConfigFieldAckWait, "ack_wait"},
			{brokernats.ConfigFieldMaxDeliver, "max_deliver"},
			{brokernats.ConfigFieldRetryBackoff, "retry_backoff"},
			{brokernats.DefaultURLConfigPath, "flam.broker.defaults.brokers.nats.url"},
			{brokernats.DefaultConnectTimeoutConfigPath, "flam.broker.defaults.brokers.nats.connect_timeout"},
			{brokernats.DefaultReconnectWaitConfigPath, "flam.broker.defaults.brokers.nats.reconnect_wait"},
			{brokernats.DefaultMaxReconnectsConfigPath, "flam.broker.defaults.brokers.nats.max_reconnects"},
			{brokernats.DefaultJetStreamConfigPath, "flam.broker.defaults.brokers.nats.jetstream"},
			{brokernats.DefaultAckWaitConfigPath, "flam.broker.defaults.brokers.nats.ack_wait"},
			{brokernats.DefaultMaxDeliverConfigPath, "flam.broker.defaults.brokers.nats.max_deliver"},
			{brokernats.DefaultRetryBackoffConfigPath, "flam.broker.defaults.brokers.nats.retry_backoff"},
			{brokernats.ErrorFieldID, "id"},
			{brokernats.ErrorFieldField, "field"},
			{brokernats.ErrorFieldURL, "url"},
			{brokernats.ErrorFieldStream, "stream"},
		} {
			if pair[0] != pair[1] {
				t.Errorf("constant = %q, want %q", pair[0], pair[1])
			}
		}
	})
}

func Test_Nats_Create(t *testing.T) {
	t.Run("should refuse the invalid fields", func(t *testing.T) {
		for _, tc := range []struct {
			name  string
			field string
			value any
		}{
			{"empty url", brokernats.ConfigFieldURL, ""},
			{"non-string name", brokernats.ConfigFieldName, 1},
			{"non-string token", brokernats.ConfigFieldToken, 1},
			{"non-string user", brokernats.ConfigFieldUser, 1},
			{"non-string password", brokernats.ConfigFieldPassword, 1},
			{"non-string credentials", brokernats.ConfigFieldCredentials, 1},
			{"zero connect timeout", brokernats.ConfigFieldConnectTimeout, "0s"},
			{"unparsable reconnect wait", brokernats.ConfigFieldReconnectWait, "soon"},
			{"max reconnects under -1", brokernats.ConfigFieldMaxReconnects, -2},
			{"non-string queue", brokernats.ConfigFieldQueue, 1},
			{"non-boolean jetstream", brokernats.ConfigFieldJetStream, "yes"},
			{"non-string stream", brokernats.ConfigFieldStream, 1},
			{"non-list subjects", brokernats.ConfigFieldSubjects, "a"},
			{"non-string durable", brokernats.ConfigFieldDurable, 1},
			{"zero ack wait", brokernats.ConfigFieldAckWait, "0s"},
			{"max deliver under -1", brokernats.ConfigFieldMaxDeliver, -2},
			{"zero retry backoff", brokernats.ConfigFieldRetryBackoff, "0s"},
			{"negative retry backoff", brokernats.ConfigFieldRetryBackoff, "-1s"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := create(t, brokernats.Driver, container.Bag{tc.field: tc.value}, nil)
				assertInvalid(t, err, brokernats.ErrInvalidField, tc.field)
			})
		}
		t.Run("jetstream without a stream", func(t *testing.T) {
			_, err := create(t, brokernats.Driver, container.Bag{brokernats.ConfigFieldJetStream: true}, nil)
			assertInvalid(t, err, brokernats.ErrInvalidField, brokernats.ConfigFieldStream)
		})
	})

	t.Run("should fail when it cannot connect", func(t *testing.T) {
		s := natsServer(t, nil)
		url := s.ClientURL()
		s.Shutdown()
		_, err := create(t, brokernats.Driver, container.Bag{brokernats.ConfigFieldURL: url}, nil)
		var e *flam.Error
		if !errors.Is(err, brokernats.ErrConnect) || !errors.As(errors.Unwrap(err), &e) {
			t.Fatalf("Get() = %v, want ErrConnect", err)
		}
		testutil.Context(t, e, map[string]any{"id": "main", "url": url})

		live := natsServer(t, nil)
		_, err = create(t, brokernats.Driver, container.Bag{
			brokernats.ConfigFieldURL:         live.ClientURL(),
			brokernats.ConfigFieldCredentials: t.TempDir() + "/missing.creds",
		}, nil)
		if !errors.Is(err, brokernats.ErrConnect) {
			t.Fatalf("Get() = %v, want ErrConnect", err)
		}
	})

	t.Run("should redact the credentials of the url of the error", func(t *testing.T) {
		s := natsServer(t, nil)
		address := strings.TrimPrefix(s.ClientURL(), "nats://")
		s.Shutdown()
		for _, tc := range []struct {
			name string
			url  string
			want string
		}{
			{"user and password", "nats://user:secret@" + address, "nats://user:xxxxx@" + address},
			{"token", "nats://secret@" + address, "nats://xxxxx@" + address},
			{"servers", "nats://" + address + ",nats://user:secret@" + address, "nats://" + address + ",nats://user:xxxxx@" + address},
			{"no scheme", "user:secret@" + address, "xxxxx@" + address},
		} {
			t.Run(tc.name, func(t *testing.T) {
				_, err := create(t, brokernats.Driver, container.Bag{
					brokernats.ConfigFieldURL:            tc.url,
					brokernats.ConfigFieldConnectTimeout: "100ms",
				}, nil)
				var e *flam.Error
				if !errors.Is(err, brokernats.ErrConnect) || !errors.As(errors.Unwrap(err), &e) {
					t.Fatalf("Get() = %v, want ErrConnect", err)
				}
				testutil.Context(t, e, map[string]any{"id": "main", "url": tc.want})
				if strings.Contains(err.Error(), "secret") {
					t.Errorf("Get() = %v, holding the secret", err)
				}
			})
		}
	})

	t.Run("should authenticate with a token", func(t *testing.T) {
		s := natsServer(t, func(o *server.Options) { o.Authorization = "secret" })
		_, err := create(t, brokernats.Driver, container.Bag{brokernats.ConfigFieldURL: s.ClientURL()}, nil)
		if !errors.Is(err, brokernats.ErrConnect) {
			t.Fatalf("Get() = %v, want ErrConnect", err)
		}
		natsBroker(t, s, container.Bag{brokernats.ConfigFieldToken: "secret"})
	})

	t.Run("should authenticate with a user and a password", func(t *testing.T) {
		s := natsServer(t, func(o *server.Options) { o.Username, o.Password = "user", "pass" })
		natsBroker(t, s, container.Bag{brokernats.ConfigFieldUser: "user", brokernats.ConfigFieldPassword: "pass"})
	})

	t.Run("should fail when the stream cannot be created", func(t *testing.T) {
		s := natsServer(t, nil)
		_, err := create(t, brokernats.Driver, container.Bag{
			brokernats.ConfigFieldURL:       s.ClientURL(),
			brokernats.ConfigFieldJetStream: true,
			brokernats.ConfigFieldStream:    "in.valid",
			brokernats.ConfigFieldSubjects:  []any{"orders.>"},
		}, nil)
		var e *flam.Error
		if !errors.Is(err, brokernats.ErrStream) || !errors.As(errors.Unwrap(err), &e) {
			t.Fatalf("Get() = %v, want ErrStream", err)
		}
		testutil.Context(t, e, map[string]any{"id": "main", "stream": "in.valid"})
	})
}

func Test_Nats_Common(t *testing.T) {
	t.Run("should check the topic and the handler, and refuse once closed", func(t *testing.T) {
		assertCommon(t, natsBroker(t, natsServer(t, nil), container.Bag{}), "nats")
	})
}

func Test_Nats_Broadcasts(t *testing.T) {
	s := natsServer(t, nil)
	for _, tc := range []struct {
		name   string
		fields container.Bag
		want   bool
	}{
		{"core nats without a queue group", container.Bag{}, true},
		{"core nats with a queue group", container.Bag{brokernats.ConfigFieldQueue: "workers"}, false},
		{"jetstream", container.Bag{brokernats.ConfigFieldJetStream: true, brokernats.ConfigFieldStream: "ORDERS"}, false},
	} {
		t.Run("should tell whether it broadcasts with "+tc.name, func(t *testing.T) {
			assertBroadcasts(t, natsBroker(t, s, tc.fields), tc.want)
		})
	}
}

func Test_Nats_Core(t *testing.T) {
	ctx := context.Background()

	t.Run("should deliver the messages to every subscription", func(t *testing.T) {
		b := natsBroker(t, natsServer(t, nil), container.Bag{})
		first, firstCh := collect(func(int) error { return errors.New("ignored") })
		second, secondCh := collect(nil)
		_, err := b.Subscribe(ctx, "orders.*", first)
		testutil.NoError(t, err)
		_, err = b.Subscribe(ctx, "orders.created", second)
		testutil.NoError(t, err)

		testutil.NoError(t, b.Publish(ctx, "orders.created", []byte("one"), map[string]string{"h": "v"}))
		testutil.NoError(t, b.Publish(ctx, "orders.created", []byte("two"), nil))
		want := []received{
			{topic: "orders.created", payload: "one", headers: map[string]string{"h": "v"}},
			{topic: "orders.created", payload: "two", headers: map[string]string{}},
		}
		for _, ch := range []<-chan received{firstCh, secondCh} {
			for _, w := range want {
				testutil.Equal(t, "message", next(t, ch), w)
			}
		}
	})

	t.Run("should deliver each message to one subscription of the queue group", func(t *testing.T) {
		b := natsBroker(t, natsServer(t, nil), container.Bag{brokernats.ConfigFieldQueue: "workers"})
		handler, ch := collect(nil)
		_, err := b.Subscribe(ctx, "orders", handler)
		testutil.NoError(t, err)
		_, err = b.Subscribe(ctx, "orders", handler)
		testutil.NoError(t, err)
		for _, payload := range []string{"1", "2", "3"} {
			testutil.NoError(t, b.Publish(ctx, "orders", []byte(payload), nil))
		}
		got := map[string]bool{}
		for range 3 {
			got[next(t, ch).payload] = true
		}
		testutil.Equal(t, "payloads", got, map[string]bool{"1": true, "2": true, "3": true})
		none(t, ch, quiet)
	})

	t.Run("should stop delivering once closed", func(t *testing.T) {
		b := natsBroker(t, natsServer(t, nil), container.Bag{})
		handler, ch := collect(nil)
		sub, err := b.Subscribe(ctx, "orders", handler)
		testutil.NoError(t, err)
		testutil.NoError(t, sub.Close())
		testutil.NoError(t, b.Publish(ctx, "orders", []byte("lost"), nil))
		none(t, ch, quiet)
	})

	t.Run("should wait for the handler under way once closed", func(t *testing.T) {
		for _, closer := range []string{"subscription", "broker"} {
			t.Run("closing the "+closer, func(t *testing.T) {
				b := natsBroker(t, natsServer(t, nil), container.Bag{})
				started, release := make(chan struct{}), make(chan struct{})
				var returned atomic.Bool
				sub, err := b.Subscribe(ctx, "orders", func(context.Context, flam.IBrokerMessage) error {
					close(started)
					<-release
					returned.Store(true)
					return nil
				})
				testutil.NoError(t, err)
				testutil.NoError(t, b.Publish(ctx, "orders", []byte("one"), nil))
				select {
				case <-started:
				case <-time.After(timeout):
					t.Fatal("the handler was not called")
				}

				closed := make(chan error, 1)
				go func() {
					if closer == "subscription" {
						closed <- sub.Close()
					} else {
						closed <- b.Close()
					}
				}()
				select {
				case err := <-closed:
					t.Fatalf("Close() = %v while the handler runs", err)
				case <-time.After(quiet):
				}
				close(release)
				select {
				case err := <-closed:
					testutil.NoError(t, err)
				case <-time.After(timeout):
					t.Fatal("Close() did not return")
				}
				testutil.Equal(t, "returned", returned.Load(), true)
			})
		}
	})

	t.Run("should fail to subscribe to an invalid subject", func(t *testing.T) {
		b := natsBroker(t, natsServer(t, nil), container.Bag{})
		_, err := b.Subscribe(ctx, "orders..created", func(context.Context, flam.IBrokerMessage) error { return nil })
		testutil.Error(t, err, broker.ErrSubscribe,
			"unable to subscribe to nats broker topic: unable to subscribe to broker topic: nats: invalid subject",
			map[string]any{"id": "main", "topic": "orders..created"})
	})

	t.Run("should end the subscriptions once the connection is closed for good", func(t *testing.T) {
		s := natsServer(t, nil)
		b := natsBroker(t, s, container.Bag{brokernats.ConfigFieldMaxReconnects: 0})
		sub, err := b.Subscribe(ctx, "orders", func(context.Context, flam.IBrokerMessage) error { return nil })
		testutil.NoError(t, err)
		s.Shutdown()
		testutil.Error(t, ended(t, sub), broker.ErrReceive,
			"unable to receive nats broker message: unable to receive broker message: nats broker connection closed",
			map[string]any{"id": "main", "topic": "orders"})
	})

	t.Run("should fail once the connection is closed", func(t *testing.T) {
		s := natsServer(t, nil)
		b := natsBroker(t, s, container.Bag{brokernats.ConfigFieldMaxReconnects: 0})
		s.Shutdown()
		var err error
		testutil.Eventually(t, "the failure to publish", timeout, func() bool {
			err = b.Publish(ctx, "orders", nil, nil)
			return err != nil
		})
		if !errors.Is(err, broker.ErrPublish) {
			t.Fatalf("Publish() = %v, want ErrPublish", err)
		}
		_, err = b.Subscribe(ctx, "orders", func(context.Context, flam.IBrokerMessage) error { return nil })
		if !errors.Is(err, broker.ErrSubscribe) {
			t.Fatalf("Subscribe() = %v, want ErrSubscribe", err)
		}
	})
}

func Test_Nats_JetStream(t *testing.T) {
	ctx := context.Background()
	jetStream := func(fields container.Bag) container.Bag {
		fields[brokernats.ConfigFieldJetStream] = true
		fields[brokernats.ConfigFieldStream] = "ORDERS"
		fields[brokernats.ConfigFieldSubjects] = []any{"orders.>"}
		return fields
	}

	t.Run("should deliver the messages stored once subscribed", func(t *testing.T) {
		b := natsBroker(t, natsServer(t, nil), jetStream(container.Bag{}))
		testutil.NoError(t, b.Publish(ctx, "orders.created", []byte("before"), nil))
		handler, ch := collect(nil)
		sub, err := b.Subscribe(ctx, "orders.created", handler)
		testutil.NoError(t, err)
		testutil.NoError(t, b.Publish(ctx, "orders.created", []byte("after"), map[string]string{"h": "v"}))
		testutil.Equal(t, "message", next(t, ch),
			received{id: "2", topic: "orders.created", payload: "after", headers: map[string]string{"h": "v"}})
		none(t, ch, quiet)
		testutil.NoError(t, sub.Close())
	})

	t.Run("should publish with a nil context", func(t *testing.T) {
		b := natsBroker(t, natsServer(t, nil), jetStream(container.Bag{}))
		//lint:ignore SA1012 a nil context, untraced, is what is tested
		testutil.NoError(t, b.Publish(nil, "orders.created", []byte("one"), nil)) //nolint:staticcheck // as above
	})

	t.Run("should deliver again the failed messages after the retry backoff", func(t *testing.T) {
		b := natsBroker(t, natsServer(t, nil), jetStream(container.Bag{
			brokernats.ConfigFieldDurable:      "workers",
			brokernats.ConfigFieldRetryBackoff: "200ms",
		}))
		var failedAt time.Time
		handler, ch := collect(func(n int) error {
			if n == 1 {
				failedAt = time.Now()
				return errors.New("failed")
			}
			return nil
		})
		_, err := b.Subscribe(ctx, "orders.created", handler)
		testutil.NoError(t, err)
		testutil.NoError(t, b.Publish(ctx, "orders.created", []byte("retried"), nil))
		first, second := next(t, ch), next(t, ch)
		if elapsed := time.Since(failedAt); elapsed < 200*time.Millisecond {
			t.Errorf("redelivered after %v, want the retry backoff of 200ms at least", elapsed)
		}
		testutil.Equal(t, "redelivered", second, first)
		none(t, ch, quiet)
	})

	t.Run("should give each topic a consumer of its own", func(t *testing.T) {
		b := natsBroker(t, natsServer(t, nil), jetStream(container.Bag{}))
		topics := []string{"orders.a_b", "orders.a.b", "orders.*", "orders.>"}
		chans := make([]<-chan received, len(topics))
		for i, topic := range topics {
			var handler flam.BrokerHandler
			handler, chans[i] = collect(nil)
			_, err := b.Subscribe(ctx, topic, handler)
			testutil.NoError(t, err)
		}
		testutil.NoError(t, b.Publish(ctx, "orders.a_b", []byte("underscore"), nil))
		testutil.NoError(t, b.Publish(ctx, "orders.a.b", []byte("dot"), nil))
		for i, want := range [][]string{{"underscore"}, {"dot"}, {"underscore"}, {"underscore", "dot"}} {
			for _, payload := range want {
				got := next(t, chans[i])
				testutil.Equal(t, topics[i]+" payload", got.payload, payload)
			}
			none(t, chans[i], quiet)
		}
	})

	t.Run("should consume the topics too long for a consumer name", func(t *testing.T) {
		b := natsBroker(t, natsServer(t, nil), jetStream(container.Bag{}))
		long := "orders.x" + strings.Repeat("é", 60) // cut within a rune
		longer := long + "y"
		handler, ch := collect(nil)
		_, err := b.Subscribe(ctx, long, handler)
		testutil.NoError(t, err)
		other, otherCh := collect(nil)
		_, err = b.Subscribe(ctx, longer, other)
		testutil.NoError(t, err)
		testutil.NoError(t, b.Publish(ctx, long, []byte("one"), nil))
		testutil.NoError(t, b.Publish(ctx, longer, []byte("two"), nil))
		testutil.Equal(t, "long", next(t, ch), received{id: "1", topic: long, payload: "one", headers: map[string]string{}})
		testutil.Equal(t, "longer", next(t, otherCh), received{id: "2", topic: longer, payload: "two", headers: map[string]string{}})
		none(t, ch, quiet)
		none(t, otherCh, 0)
	})

	t.Run("should use the stream as it exists without subjects", func(t *testing.T) {
		s := natsServer(t, nil)
		natsBroker(t, s, jetStream(container.Bag{}))
		b := natsBroker(t, s, container.Bag{brokernats.ConfigFieldJetStream: true, brokernats.ConfigFieldStream: "ORDERS"})
		handler, ch := collect(nil)
		_, err := b.Subscribe(ctx, "orders.created", handler)
		testutil.NoError(t, err)
		testutil.NoError(t, b.Publish(ctx, "orders.created", []byte("one"), nil))
		testutil.Equal(t, "payload", next(t, ch).payload, "one")
	})

	t.Run("should end the subscription once its consumer is deleted", func(t *testing.T) {
		s := natsServer(t, nil)
		b := natsBroker(t, s, jetStream(container.Bag{}))
		sub, err := b.Subscribe(ctx, "orders.created", func(context.Context, flam.IBrokerMessage) error { return nil })
		testutil.NoError(t, err)

		conn, err := natsgo.Connect(s.ClientURL())
		testutil.NoError(t, err)
		defer conn.Close()
		js, err := jetstream.New(conn)
		testutil.NoError(t, err)
		stream, err := js.Stream(ctx, "ORDERS")
		testutil.NoError(t, err)
		names := stream.ConsumerNames(ctx)
		for name := range names.Name() {
			testutil.NoError(t, stream.DeleteConsumer(ctx, name))
		}
		testutil.NoError(t, names.Err())

		err = ended(t, sub)
		if !errors.Is(err, broker.ErrReceive) || !errors.Is(err, jetstream.ErrConsumerDeleted) {
			t.Fatalf("Err() = %v, want ErrReceive and ErrConsumerDeleted", err)
		}
		testutil.Context(t, err.(*flam.Error), map[string]any{"id": "main", "topic": "orders.created"})
	})

	t.Run("should fail outside of the stream", func(t *testing.T) {
		s := natsServer(t, nil)
		b := natsBroker(t, s, jetStream(container.Bag{}))
		err := b.Publish(ctx, "other", nil, nil)
		if !errors.Is(err, broker.ErrPublish) {
			t.Fatalf("Publish() = %v, want ErrPublish", err)
		}
		missing := natsBroker(t, s, container.Bag{brokernats.ConfigFieldJetStream: true, brokernats.ConfigFieldStream: "MISSING"})
		_, err = missing.Subscribe(ctx, "orders.created", func(context.Context, flam.IBrokerMessage) error { return nil })
		if !errors.Is(err, broker.ErrSubscribe) {
			t.Fatalf("Subscribe() = %v, want ErrSubscribe", err)
		}
	})
}

func Test_Nats_Ping(t *testing.T) {
	s := natsServer(t, nil)
	b := natsBroker(t, s, container.Bag{})
	pinger, ok := b.(flam.IHealthPinger)
	testutil.Equal(t, "IHealthPinger", ok, true)

	t.Run("should ping the open connection, with or without a context", func(t *testing.T) {
		testutil.NoError(t, pinger.Ping(context.Background()))
		var nilCtx context.Context
		testutil.NoError(t, pinger.Ping(nilCtx))
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		testutil.NoError(t, pinger.Ping(ctx))
	})

	t.Run("should fail to ping once closed", func(t *testing.T) {
		testutil.NoError(t, b.Close())
		if err := pinger.Ping(context.Background()); err == nil {
			t.Error("Ping() = nil, want the error of the closed connection")
		}
	})
}
