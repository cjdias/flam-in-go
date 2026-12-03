package timeout

import (
	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/internal/settings"
)

// creatorArgs are the dependencies of the creator, taken from the
// container. The logger is optional: without it, the middlewares report
// the panics of the handlers raised once their request was answered to
// the standard logger.
type creatorArgs struct {
	dig.In

	Config flam.IConfig
	Logger flam.ILogger `optional:"true"`
}

// newCreator returns the [flam.IRestMiddlewareCreator] of the timeout
// middlewares, reading the defaults of the missing fields from the
// configuration. It is the provider registered by the bundle returned from
// [NewBundle].
func newCreator(
	args creatorArgs,
) flam.IRestMiddlewareCreator {
	return &creator{
		config: args.Config,
		logger: args.Logger,
	}
}

// creator is the [flam.IRestMiddlewareCreator] of the configurations with
// the [Driver] driver.
type creator struct {
	config flam.IConfig
	logger flam.ILogger
}

func (c *creator) Accept(
	bag flam.IBag,
) bool {
	return bag.String(factory.ConfigFieldDriver) == Driver
}

// Create returns the middleware of the timeout, the channel and the level
// of the configuration, or of their defaults, reporting to the logger of
// the container, if any.
func (c *creator) Create(
	bag flam.IBag,
) (flam.IRestMiddleware, error) {
	id := bag.String(factory.ConfigFieldId)

	timeout, ok := settings.Duration(settings.Field(c.config, bag, ConfigFieldTimeout, DefaultTimeoutConfigPath, defaultTimeout))
	if !ok || timeout == 0 {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldTimeout)
	}
	channel, ok := settings.Field(c.config, bag, ConfigFieldChannel, DefaultChannelConfigPath, defaultChannel).(string)
	if !ok || channel == "" {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldChannel)
	}
	const invalid = flam.LogLevel(-1)
	level := flam.LogNone.From(settings.Field(c.config, bag, ConfigFieldLevel, DefaultLevelConfigPath, defaultLevel), invalid)
	if level == invalid {
		return nil, newErrInvalidField(creatorCreateMessage, id, ConfigFieldLevel)
	}

	return &middleware{
		id:      id,
		timeout: timeout,
		logger:  c.logger,
		channel: channel,
		level:   level,
	}, nil
}

// creatorCreateMessage is the message of the errors returned by Create.
const creatorCreateMessage = "unable to create timeout rest middleware"
