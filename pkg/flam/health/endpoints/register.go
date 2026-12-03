package endpoints

import (
	"context"
	"net/http"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/rest"
)

// newRegister returns the register of the endpoints of the probes of the
// registry, for the group and at the paths of the configuration, or their
// defaults, exposing the errors of the checks as configured at
// ExposeErrorsConfigPath, failing with ErrInvalidField for a value that
// is not a non-empty string, or not a bool. It is the provider registered
// by the bundle returned from [NewBundle].
func newRegister(
	config flam.IConfig,
	registry flam.IHealthRegistry,
) (flam.IRestEndpointRegister, error) {
	r := &register{registry: registry}
	for _, field := range []struct {
		path   string
		def    string
		target *string
	}{
		{GroupConfigPath, defaultGroup, &r.group},
		{LivenessConfigPath, defaultLiveness, &r.liveness},
		{ReadinessConfigPath, defaultReadiness, &r.readiness},
	} {
		s, ok := config.Get(field.path, field.def).(string)
		if !ok || s == "" {
			return nil, newErrInvalidField(registerNewMessage, field.path)
		}
		*field.target = s
	}
	expose, ok := config.Get(ExposeErrorsConfigPath, defaultExpose).(bool)
	if !ok {
		return nil, newErrInvalidField(registerNewMessage, ExposeErrorsConfigPath)
	}
	r.expose = expose
	return r, nil
}

// register is the [flam.IRestEndpointRegister] of the endpoints of the
// probes.
type register struct {
	registry  flam.IHealthRegistry
	group     string
	liveness  string
	readiness string
	expose    bool // whether the reports hold the errors of the checks
}

// compile time check that *register implements IRestEndpointRegister
var _ flam.IRestEndpointRegister = (*register)(nil)

func (r *register) Group() string {
	return r.group
}

// Register registers the endpoint of the liveness probe, then the one of
// the readiness probe, failing with the error of the router.
func (r *register) Register(
	router flam.IRestRouter,
) error {
	if err := router.Handle(
		flam.RestEndpoint{Id: LivenessEndpointId, Pattern: http.MethodGet + " " + r.liveness},
		serve(r.registry.Liveness, r.expose),
	); err != nil {
		return err
	}
	return router.Handle(
		flam.RestEndpoint{Id: ReadinessEndpointId, Pattern: http.MethodGet + " " + r.readiness},
		serve(r.registry.Readiness, r.expose),
	)
}

// registerNewMessage is the message of the errors returned by
// newRegister.
const registerNewMessage = "unable to create health endpoints"

// serve returns the handler answering with the report of the probe, as
// the data of the envelope when the probe succeeds, or else as the
// ContextFieldReport of its error, of the 503 status, the errors of the
// checks being left out unless expose.
func serve(
	probe func(ctx context.Context) flam.HealthReport,
	expose bool,
) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		report := probe(req.Context())
		if !expose {
			for i := range report.Checks {
				report.Checks[i].Error = ""
			}
		}
		env := envelope.NewEnvelope(report)
		if !report.Healthy() {
			env = envelope.NewEnvelope().WithNewError(http.StatusServiceUnavailable, ErrUnhealthy,
				map[string]any{ContextFieldReport: report})
		}
		w.Header().Set("Cache-Control", "no-store")
		_ = rest.WriteEnvelope(w, req, env)
	})
}
