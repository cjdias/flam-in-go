# translator examples

Programs showing the translator feature of flam: translators of the
languages of the drivers (English, Portuguese, Spanish, French and German)
created from the configuration, each starting with its texts, over the
go-playground universal translator, which also formats the numbers,
currencies and dates of its locale. The validator feature uses them to
translate the messages of the validation failures, as the
[validator](../validator) examples show.

| Example | Shows |
|---|---|
| [languages](languages) | translators of three languages configured inline, a second translator of a driver under an id of its own, texts with parameters, nested keys, cardinal, ordinal and range plural texts, number, currency, percent and date formatting, texts added at run time, and the errors of an unknown key and of an unknown translator |

Run it from the root of the repository:

```
go run ./examples/translator/languages
```
