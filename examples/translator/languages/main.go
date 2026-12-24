// Command languages shows the translator feature of flam: translators of
// several languages configured inline, each starting with its texts, and
// used to translate plain texts, texts taking parameters, nested keys,
// plural texts (cardinal, ordinal and range), and to format numbers,
// currencies and dates the way each locale writes them.
//
// Run it from the root of the repository:
//
//	go run ./examples/translator/languages
//
// It needs no external service.
package main

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/go-playground/locales"
	"github.com/go-playground/locales/currency"

	"github.com/cjdias/flam-in-go/pkg/flam"
	"github.com/cjdias/flam-in-go/pkg/flam/app"
	"github.com/cjdias/flam-in-go/pkg/flam/container"
	"github.com/cjdias/flam-in-go/pkg/flam/factory"
	"github.com/cjdias/flam-in-go/pkg/flam/translator"
	"github.com/cjdias/flam-in-go/pkg/flam/translator/translators"
	"github.com/cjdias/flam-in-go/pkg/flam/translator/translators/english"
	"github.com/cjdias/flam-in-go/pkg/flam/translator/translators/french"
	"github.com/cjdias/flam-in-go/pkg/flam/translator/translators/portuguese"
)

// config is the configuration of the example, given to app.New. It is
// the equivalent of this YAML:
//
//	flam:
//	  translator:
//	    translators:
//	      en:
//	        translations:
//	          welcome: "Welcome, {0}!"
//	          cart: "{0} has {1} items in the cart"
//	          days_left:
//	            cardinal: {one: "{0} day left", other: "{0} days left"}
//	          place:
//	            ordinal: {one: "{0}st", two: "{0}nd", few: "{0}rd", other: "{0}th"}
//	          nights:
//	            range: {other: "{0}-{1} nights"}
//	          errors:
//	            required: "{0} is required"
//	      pt:
//	        translations: {...}
//	      fr:
//	        translations: {...}
//	      en_pirate:
//	        driver: flam.translator.translators.driver.english
//	        translations:
//	          welcome: "Ahoy, {0}!"
//
// Each translator is configured by its id under translator.ConfigPath
// ("flam.translator.translators"). The driver bundles of the languages
// already configure a translator of their id ("en", "pt", "es", "fr",
// "de") with their driver, as a default: the configuration only adds the
// texts. A translator of any other id, such as "en_pirate", names its
// driver with the factory.ConfigFieldDriver field ("driver"), the field
// every flam factory uses to pick the creator of a resource.
//
// A dotted key such as translator.ConfigPath is expanded into nested bags
// by app.New, so it can be used directly as a key of the bag.
func config() container.Bag {
	return container.Bag{
		translator.ConfigPath: container.Bag{
			english.Id: container.Bag{
				// translator.ConfigFieldTranslations ("translations")
				// holds the texts the translator starts with.
				translator.ConfigFieldTranslations: container.Bag{
					// A string is the text of its key. {0}, {1}...
					// are replaced by the parameters given to T.
					"welcome": "Welcome, {0}!",
					"cart":    "{0} has {1} items in the cart",
					// A bag holding a "cardinal" field is a plural text,
					// chosen by the number of things: one text per plural
					// rule of the locale (English has "one" and "other").
					"days_left": container.Bag{
						translator.TranslationFieldCardinal: container.Bag{
							"one":   "{0} day left",
							"other": "{0} days left",
						},
					},
					// An "ordinal" plural text is chosen by a position:
					// English has the one (1st), two (2nd), few (3rd) and
					// other (4th) ordinal rules.
					"place": container.Bag{
						translator.TranslationFieldOrdinal: container.Bag{
							"one":   "{0}st",
							"two":   "{0}nd",
							"few":   "{0}rd",
							"other": "{0}th",
						},
					},
					// A "range" plural text is chosen by a range of
					// numbers, such as "1-3", taking {0} and {1}.
					"nights": container.Bag{
						translator.TranslationFieldRange: container.Bag{
							"other": "{0}-{1} nights",
						},
					},
					// Any other bag groups keys: this one holds the
					// "errors.required" key.
					"errors": container.Bag{
						"required": "{0} is required",
					},
				},
			},
			portuguese.Id: container.Bag{
				translator.ConfigFieldTranslations: container.Bag{
					"welcome": "Bem-vindo, {0}!",
					"cart":    "{0} tem {1} artigos no carrinho",
					"days_left": container.Bag{
						translator.TranslationFieldCardinal: container.Bag{
							"one":   "falta {0} dia",
							"other": "faltam {0} dias",
						},
					},
					// Portuguese has a single ordinal rule, "other".
					"place": container.Bag{
						translator.TranslationFieldOrdinal: container.Bag{
							"other": "{0}.º",
						},
					},
					// and the "one" and "other" range rules.
					"nights": container.Bag{
						translator.TranslationFieldRange: container.Bag{
							"one":   "{0}-{1} noite",
							"other": "{0}-{1} noites",
						},
					},
					"errors": container.Bag{
						"required": "{0} é obrigatório",
					},
				},
			},
			french.Id: container.Bag{
				translator.ConfigFieldTranslations: container.Bag{
					"welcome": "Bienvenue, {0} !",
					"cart":    "{0} a {1} articles dans le panier",
					"days_left": container.Bag{
						translator.TranslationFieldCardinal: container.Bag{
							"one":   "{0} jour restant",
							"other": "{0} jours restants",
						},
					},
					"place": container.Bag{
						translator.TranslationFieldOrdinal: container.Bag{
							"one":   "{0}er",
							"other": "{0}e",
						},
					},
					"nights": container.Bag{
						translator.TranslationFieldRange: container.Bag{
							"one":   "{0}-{1} nuit",
							"other": "{0}-{1} nuits",
						},
					},
					"errors": container.Bag{
						"required": "{0} est obligatoire",
					},
				},
			},
			// A second English translator, under an id of its own: it
			// names its driver, as no bundle configures this id.
			"en_pirate": container.Bag{
				factory.ConfigFieldDriver: english.Driver,
				translator.ConfigFieldTranslations: container.Bag{
					"welcome": "Ahoy, {0}!",
				},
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

	// translator.NewBundle provides the flam.ITranslatorFactory, which
	// creates the translators from the configuration at ConfigPath with
	// the creators of the translator.CreatorGroup container group.
	// translators.NewBundle registers the driver of every language
	// (english, portuguese, spanish, french and german), each providing
	// its creator in that group and configuring its default translator.
	// Register a single driver bundle, such as english.NewBundle(),
	// instead to link that language only.
	if err := a.RegisterBundle(translator.NewBundle()); err != nil {
		log.Fatal(err)
	}
	if err := a.RegisterBundle(translators.NewBundle()); err != nil {
		log.Fatal(err)
	}

	// The factory is taken from the container like any other value.
	if err := a.Invoke(run); err != nil {
		log.Fatal(err)
	}
}

// run uses the translator factory taken from the container.
func run(f flam.ITranslatorFactory) error {
	// Available lists the configured ids: the default translators of the
	// five drivers, and the one added by the configuration.
	fmt.Println("1. configured translators:", f.Available())

	// Get creates a translator on first use, loading its texts, and keeps
	// it: later calls return the same translator.
	for _, id := range []string{english.Id, portuguese.Id, french.Id} {
		t, err := f.Get(id)
		if err != nil {
			return err
		}
		fmt.Printf("\n2. translator %q, locale %q\n", t.Id(), t.Locale())
		if err := translate(t); err != nil {
			return err
		}
	}

	// The same driver serves several translators, each with its texts.
	pirate, err := f.Get("en_pirate")
	if err != nil {
		return err
	}
	welcome, _ := pirate.T("welcome", "Ann")
	fmt.Printf("\n3. translator %q (english driver): %s\n", pirate.Id(), welcome)

	// The translators take new texts at run time too, such as texts read
	// from a database. The last argument tells whether to override a
	// text of the same key: adding a key twice without it fails.
	en, err := f.Get(english.Id)
	if err != nil {
		return err
	}
	if err := en.Add("goodbye", "Goodbye, {0}.", false); err != nil {
		return err
	}
	goodbye, _ := en.T("goodbye", "Ann")
	fmt.Println("4. text added at run time:", goodbye)
	if err := en.Add("goodbye", "Bye!", false); err != nil {
		fmt.Println("   adding it again without override fails:", err)
	}

	// Translating a key the translator does not hold fails with the
	// go-playground ErrUnknowTranslation error (sic), rather than
	// returning the key: the caller decides what to show instead.
	if _, err := en.T("unknown"); err != nil {
		fmt.Println("5. unknown key:", err)
	}

	// Asking the factory for an id that has no configuration fails too.
	if _, err := f.Get("ja"); errors.Is(err, factory.ErrUnknownID) {
		fmt.Println("6. unknown translator id:", err)
	}
	return nil
}

// translate prints the texts of the translator, and formats numbers,
// currencies and dates in its locale.
func translate(t flam.ITranslator) error {
	// T translates a key, replacing {0}, {1}... with the parameters,
	// which are strings: format numbers first, with the locale.
	welcome, err := t.T("welcome", "Ann")
	if err != nil {
		return err
	}
	cart, err := t.T("cart", "Ann", t.FmtNumber(1234, 0))
	if err != nil {
		return err
	}
	required, err := t.T("errors.required", "email")
	if err != nil {
		return err
	}
	fmt.Println("   T:", welcome, "|", cart, "|", required)

	// C picks the cardinal text of the number, here with 0 decimals
	// ("v", the number of visible decimals, matters for some locales),
	// and replaces {0} with the formatted number given.
	for _, n := range []float64{1, 3} {
		text, err := t.C("days_left", n, 0, t.FmtNumber(n, 0))
		if err != nil {
			return err
		}
		fmt.Println("   C:", text)
	}

	// O picks the ordinal text of the position.
	var places []string
	for _, n := range []float64{1, 2, 3, 4} {
		text, err := t.O("place", n, 0, t.FmtNumber(n, 0))
		if err != nil {
			return err
		}
		places = append(places, text)
	}
	fmt.Println("   O:", strings.Join(places, " "))

	// R picks the range text of the two numbers, each with its number
	// of decimals, and replaces {0} and {1} with the formatted numbers.
	nights, err := t.R("nights", 1, 0, 3, 0, t.FmtNumber(1, 0), t.FmtNumber(3, 0))
	if err != nil {
		return err
	}
	fmt.Println("   R:", nights)

	// The translator embeds the go-playground locale, which formats the
	// numbers, currencies, percentages and dates as the locale writes
	// them, and tells its plural rules.
	date := time.Date(2026, time.December, 24, 18, 30, 0, 0, time.UTC)
	fmt.Println("   number:", t.FmtNumber(1234567.891, 2),
		"| currency:", t.FmtCurrency(1234.5, 2, currency.EUR),
		"| percent:", t.FmtPercent(12.5, 1),
		"| date:", t.FmtDateLong(date))
	fmt.Println("   cardinal plural rules:", rules(t.PluralsCardinal()))
	return nil
}

// rules returns the names of the plural rules.
func rules(rs []locales.PluralRule) []string {
	names := make([]string, 0, len(rs))
	for _, r := range rs {
		names = append(names, r.String())
	}
	return names
}
