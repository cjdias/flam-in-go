// Command structs shows the validator feature of flam: validating structs
// against the rules of their validate struct tags, reading the failures
// as flam.ValidationError values (field path, field id, rule code and
// message), and translating their messages into the language of a
// translator, replacing some of them with texts of the application.
//
// Run it from the root of the repository:
//
//	go run ./examples/validator/structs
//
// It needs no external service. The examples/validator/converters example
// shows how to turn the failures into REST envelopes or any other shape.
package main

import (
	"errors"
	"fmt"
	"log"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/translator"
	"github.com/cjdias/flam-in-go/pkg/flam/translator/translators/english"
	"github.com/cjdias/flam-in-go/pkg/flam/translator/translators/portuguese"
	"github.com/cjdias/flam-in-go/pkg/flam/validator"
	"github.com/cjdias/flam-in-go/pkg/flam/validator/parsers"
	"github.com/cjdias/flam-in-go/pkg/flam/validator/parsers/standard"
	"github.com/cjdias/flam-in-go/pkg/flam/validator/validators"
	validatorstandard "github.com/cjdias/flam-in-go/pkg/flam/validator/validators/standard"
)

// address is a nested struct: its fields are validated too, and their
// failures are named by their path from the validated value, such as
// "Address.Street".
type address struct {
	// The validate tag holds the go-playground rules of the field, and
	// the paramId tag its id, given as the ParamId of its failures, so
	// that a client can match a failure to a field of its form without
	// parsing names. The name of the id tag is set by the
	// standard.ConfigFieldAnnotation field of the parser ("paramId"
	// unless set).
	Street string `validate:"required" paramId:"10"`
	Zip    string `validate:"required,len=8" paramId:"11"`
}

// signup is the value validated by the example, such as the body of a
// request. go-playground validates exported fields only.
type signup struct {
	Name    string   `validate:"required,min=2" paramId:"1"`
	Email   string   `validate:"required,email" paramId:"2"`
	Age     int      `validate:"gte=18,lte=130" paramId:"3"`
	Address address  `validate:"required" paramId:"4"`
	Tags    []string `validate:"max=3,dive,alpha" paramId:"5"`
}

// config is the configuration of the example, given to app.New. It is
// the equivalent of this YAML:
//
//	flam:
//	  translator:
//	    translators:
//	      en:
//	        translations:
//	          required: "{0} is missing"
//	  validator:
//	    defaults:
//	      parsers:
//	        standard: {translator: en}
//	    parsers:
//	      pt: {driver: flam.validator.parsers.driver.standard, translator: pt}
//	      raw: {driver: flam.validator.parsers.driver.standard, translator: ""}
//	    validators:
//	      pt: {driver: flam.validator.validators.driver.standard, parser: pt}
//	      raw: {driver: flam.validator.validators.driver.standard, parser: raw}
//
// A validator (validator.ValidatorConfigPath) checks the values; it names
// its parser (validator.ConfigFieldParser), which describes each failure
// and translates its message with its translator
// (standard.ConfigFieldTranslator). The parser and validator driver
// bundles already configure a parser and a validator of id "standard",
// the parser being the default of the validators.
func config() container.Bag {
	return container.Bag{
		translator.ConfigPath: container.Bag{
			english.Id: container.Bag{
				// The messages of the parser are the texts of the
				// translator under the tags of the rules: a text of the
				// translator replaces the go-playground one, {0} being
				// the name of the field.
				translator.ConfigFieldTranslations: container.Bag{
					"required": "{0} is missing",
				},
			},
		},
		// The default translator of the standard parsers, used by those
		// without a translator field, such as the default "standard"
		// parser. Unset, the messages stay untranslated.
		standard.DefaultTranslatorConfigPath: english.Id,
		validator.ParserConfigPath: container.Bag{
			// A parser translating into Portuguese.
			"pt": container.Bag{
				factory.ConfigFieldDriver:      standard.Driver,
				standard.ConfigFieldTranslator: portuguese.Id,
			},
			// A parser without translator: an empty id leaves the
			// messages as go-playground formats them, its raw error
			// texts, overriding the default translator.
			"raw": container.Bag{
				factory.ConfigFieldDriver:      standard.Driver,
				standard.ConfigFieldTranslator: "",
			},
		},
		validator.ValidatorConfigPath: container.Bag{
			"pt": container.Bag{
				factory.ConfigFieldDriver:   validatorstandard.Driver,
				validator.ConfigFieldParser: "pt",
			},
			"raw": container.Bag{
				factory.ConfigFieldDriver:   validatorstandard.Driver,
				validator.ConfigFieldParser: "raw",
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

	// The validator feature is made of the validator bundle, providing
	// the parser, converter and validator factories, and of the bundles
	// of their drivers: parsers.NewBundle registers the standard parser
	// driver, validators.NewBundle the standard validator driver. The
	// parsers take their translators from the translator factory, so the
	// translator bundle and the drivers of the languages used come too.
	for _, b := range []flam.IBundle{
		translator.NewBundle(),
		english.NewBundle(),
		portuguese.NewBundle(),
		validator.NewBundle(),
		parsers.NewBundle(),
		validators.NewBundle(),
	} {
		if err := a.RegisterBundle(b); err != nil {
			log.Fatal(err)
		}
	}

	if err := a.Invoke(run); err != nil {
		log.Fatal(err)
	}
}

// run validates the values with the validators of the factory.
func run(f flam.IValidatorFactory) error {
	fmt.Println("1. configured validators:", f.Available())

	// Get creates the validator on first use, with its parser.
	v, err := f.Get(validatorstandard.Id)
	if err != nil {
		return err
	}

	// A valid value gives nil.
	valid := signup{
		Name:    "Ann",
		Email:   "ann@example.com",
		Age:     30,
		Address: address{Street: "Main Street", Zip: "1000-001"},
		Tags:    []string{"admin"},
	}
	fmt.Println("2. valid value:", v.Validate(&valid))

	// An invalid value gives the result of its failures: a validator
	// without converter returns them as a []flam.ValidationError.
	invalid := signup{
		Name:    "A",
		Email:   "not an email",
		Age:     12,
		Address: address{Zip: "123"},
		Tags:    []string{"ok", "n0t-alpha"},
	}
	fmt.Println("3. invalid value, English messages (some replaced by the translator):")
	if err := show(v.Validate(&invalid)); err != nil {
		return err
	}

	// The same value with the Portuguese parser.
	pt, err := f.Get("pt")
	if err != nil {
		return err
	}
	fmt.Println("4. invalid value, Portuguese messages:")
	if err := show(pt.Validate(&invalid)); err != nil {
		return err
	}

	// And without translator.
	raw, err := f.Get("raw")
	if err != nil {
		return err
	}
	fmt.Println("5. invalid value, untranslated messages:")
	if err := show(raw.Validate(&invalid)); err != nil {
		return err
	}

	// A value go-playground cannot validate, such as a value that is not
	// a struct, gives an error wrapping validator.ErrInvalidValue.
	result := v.Validate(42)
	if err, ok := result.(error); ok && errors.Is(err, validator.ErrInvalidValue) {
		fmt.Println("6. not a struct:", err)
	}
	return nil
}

// show prints the failures of a validation result.
func show(result any) error {
	failures, ok := result.([]flam.ValidationError)
	if !ok {
		return fmt.Errorf("unexpected result %T", result)
	}
	for _, e := range failures {
		// ParamName is the path of the field, ParamId its id from the
		// paramId tag, ErrorId the code of the rule, from
		// standard.TagCodes, and ErrorMessage the translated message.
		fmt.Printf("   %-16s param %-2d rule %-3d %s\n", e.ParamName, e.ParamId, e.ErrorId, e.ErrorMessage)
	}
	return nil
}
