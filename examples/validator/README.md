# validator examples

Programs showing the validator feature of flam: validators checking structs
against the go-playground rules of their `validate` tags, parsers
describing each failure as a `flam.ValidationError` (field path, field id,
rule code, and message translated by a translator of the
[translator](../translator) feature), and converters turning the failures
into the result of the validator, such as the envelope of a REST error
response.

| Example | Shows |
|---|---|
| [structs](structs) | nested structs and slices validated, the failures read as `flam.ValidationError` values, their messages in English, in Portuguese, replaced by texts of the translator, or untranslated, and a value that cannot be validated |
| [converters](converters) | the envelope converter as the default of the validators, a second envelope converter of status 422, a converter written by the application provided in the converter creator group, and a validator without converter whose failures are converted on demand |

Run them from the root of the repository:

```
go run ./examples/validator/structs
go run ./examples/validator/converters
```
