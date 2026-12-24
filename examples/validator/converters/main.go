// Command converters shows the converters of the validator feature of
// flam: a validator naming a converter turns the failures of a value into
// its own result rather than a []flam.ValidationError. The example uses
// the envelope converter, giving the flam/envelope.Envelope written by the
// REST handlers as the body of an error response, with its default 400
// status and with a 422 status of its own, and a converter written by the
// application, created by a creator provided in the converter creator
// group.
//
// Run it from the root of the repository:
//
//	go run ./examples/validator/converters
//
// It needs no external service.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"

	"go.uber.org/dig"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	flamenvelope "github.com/cjdias/flam-in-go/pkg/flam/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/translator"
	"github.com/cjdias/flam-in-go/pkg/flam/translator/translators/english"
	"github.com/cjdias/flam-in-go/pkg/flam/validator"
	"github.com/cjdias/flam-in-go/pkg/flam/validator/converters"
	"github.com/cjdias/flam-in-go/pkg/flam/validator/converters/envelope"
	"github.com/cjdias/flam-in-go/pkg/flam/validator/parsers"
	"github.com/cjdias/flam-in-go/pkg/flam/validator/parsers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/validator/validators"
	validatorstandard "github.com/cjdias/flam-in-go/pkg/flam/validator/validators/standard"
)

// login is the value validated by the example, such as the body of a
// request. The paramId tag gives the id of each field, used by the
// envelope converter to build the id of its errors.
type login struct {
	User     string `validate:"required,email" paramId:"1"`
	Password string `validate:"required,min=8" paramId:"2"`
}

// summaryDriver is the driver name of the converter written by the
// application, held by the factory.ConfigFieldDriver field of its
// configuration, as for the flam drivers.
const summaryDriver = "example.converter.summary"

// summary is a converter of the application: it turns the failures into
// a single line of text, such as for a log or a command line tool. A
// converter is a flam.IValidationErrorConverter: an Id, the id it is
// created for in its factory, and Convert.
type summary struct {
	id        string
	separator string
}

// compile time check that summary implements IValidationErrorConverter
var _ flam.IValidationErrorConverter = summary{}

func (s summary) Id() string { return s.id }

// Convert returns the messages of the failures joined by the separator.
func (s summary) Convert(errs []flam.ValidationError) any {
	messages := make([]string, 0, len(errs))
	for _, e := range errs {
		messages = append(messages, e.ErrorMessage)
	}
	return strings.Join(messages, s.separator)
}

// summaryCreator creates the summary converters for the converter
// factory, from their configuration. The factory asks each creator of the
// validator.ConverterCreatorGroup group, in turn, whether it accepts a
// configuration, and creates the converter with the first that does.
type summaryCreator struct{}

// compile time check that summaryCreator implements the creator interface
var _ flam.IValidationErrorConverterCreator = summaryCreator{}

// Accept accepts the configurations naming the summary driver.
func (summaryCreator) Accept(bag flam.IBag) bool {
	return bag.String(factory.ConfigFieldDriver) == summaryDriver
}

// Create creates the converter. The bag is a copy of the configuration of
// the converter, in which the factory set factory.ConfigFieldId to the id
// of the converter: the converter must return it from its Id method.
func (summaryCreator) Create(bag flam.IBag) (flam.IValidationErrorConverter, error) {
	return summary{
		id:        bag.String(factory.ConfigFieldId),
		separator: bag.String("separator", "; "),
	}, nil
}

// config is the configuration of the example, given to app.New. It is
// the equivalent of this YAML:
//
//	flam:
//	  validator:
//	    defaults:
//	      parsers:
//	        standard: {translator: en}
//	      validators:
//	        converter: envelope
//	    converters:
//	      unprocessable: {driver: flam.validator.converters.driver.envelope, status: 422}
//	      summary: {driver: example.converter.summary, separator: " | "}
//	    validators:
//	      unprocessable: {driver: flam.validator.validators.driver.standard, converter: unprocessable}
//	      summary: {driver: flam.validator.validators.driver.standard, converter: summary}
//	      plain: {driver: flam.validator.validators.driver.standard, converter: ""}
func config() container.Bag {
	return container.Bag{
		standard.DefaultTranslatorConfigPath: english.Id,
		// The default converter of the validators without a converter
		// field, such as the default "standard" validator: the envelope
		// converter bundle configures the "envelope" converter, but does
		// not make it the default.
		validator.DefaultConverterConfigPath: envelope.Id,
		validator.ConverterConfigPath: container.Bag{
			// A second envelope converter, its errors answering 422
			// rather than the default 400 (envelope.ConfigFieldStatus,
			// its default at envelope.DefaultStatusConfigPath).
			"unprocessable": container.Bag{
				factory.ConfigFieldDriver:  envelope.Driver,
				envelope.ConfigFieldStatus: 422,
			},
			// The converter of the application, with a field of its own.
			"summary": container.Bag{
				factory.ConfigFieldDriver: summaryDriver,
				"separator":               " | ",
			},
		},
		validator.ValidatorConfigPath: container.Bag{
			"unprocessable": container.Bag{
				factory.ConfigFieldDriver:      validatorstandard.Driver,
				validator.ConfigFieldConverter: "unprocessable",
			},
			"summary": container.Bag{
				factory.ConfigFieldDriver:      validatorstandard.Driver,
				validator.ConfigFieldConverter: "summary",
			},
			// An empty converter id overrides the default: no converter.
			"plain": container.Bag{
				factory.ConfigFieldDriver:      validatorstandard.Driver,
				validator.ConfigFieldConverter: "",
			},
		},
	}
}

func main() {
	a := app.New(config())
	defer func() {
		if err := a.Close(); err != nil {
			log.Println("close:", err)
		}
	}()

	// converters.NewBundle registers the envelope converter driver, next
	// to the bundles of the structs example.
	for _, b := range []flam.IBundle{
		translator.NewBundle(),
		english.NewBundle(),
		validator.NewBundle(),
		parsers.NewBundle(),
		validators.NewBundle(),
		converters.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}

	// The creator of the application is provided in the converter
	// creator group, where the converter factory collects its creators:
	// dig.Group adds the value to the group rather than providing it as
	// a value of its own type. This is how every flam driver plugs into
	// its feature.
	if err := a.Provide(
		func() flam.IValidationErrorConverterCreator { return summaryCreator{} },
		dig.Group(validator.ConverterCreatorGroup),
	); err != nil {
		log.Fatal(err)
	}

	if err := a.Invoke(run); err != nil {
		log.Fatal(err)
	}
}

// run validates an invalid value with each validator.
func run(f flam.IValidatorFactory) error {
	invalid := login{User: "ann", Password: "short"}

	// The default validator takes the default converter: its result is
	// an envelope.Envelope holding one error per failure.
	v, err := f.Get(validatorstandard.Id)
	if err != nil {
		return err
	}
	result := v.Validate(&invalid)
	env, ok := result.(flamenvelope.Envelope)
	if !ok {
		return fmt.Errorf("unexpected result %T", result)
	}
	// The id of each error is "p:<param id>.c:<rule code>", its message
	// and the name of its param being in its context. A REST handler
	// writes it as the body of the response, with the status of its
	// first error, as rest.Validate does.
	fmt.Println("1. envelope converter, status", env.Errors[0].Status)
	if err := printJSON(env); err != nil {
		return err
	}

	// The same envelope, with the 422 status of its converter.
	if v, err = f.Get("unprocessable"); err != nil {
		return err
	}
	env, _ = v.Validate(&invalid).(flamenvelope.Envelope)
	fmt.Println("2. envelope converter of status 422, status", env.Errors[0].Status)

	// The converter of the application.
	if v, err = f.Get("summary"); err != nil {
		return err
	}
	fmt.Println("3. summary converter:", v.Validate(&invalid))

	// No converter: the []flam.ValidationError, which envelope.Convert
	// can still turn into an envelope, such as with a status chosen by
	// the caller.
	if v, err = f.Get("plain"); err != nil {
		return err
	}
	failures, _ := v.Validate(&invalid).([]flam.ValidationError)
	fmt.Println("4. no converter:", len(failures), "failures, converted on demand:")
	return printJSON(envelope.Convert(409, failures))
}

// printJSON prints the value as indented JSON.
func printJSON(v any) error {
	out, err := json.MarshalIndent(v, "   ", "  ")
	if err != nil {
		return err
	}
	fmt.Println("  ", string(out))
	return nil
}
