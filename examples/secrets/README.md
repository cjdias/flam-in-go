# secrets examples

The secrets feature: secret stores reading the secrets of an application
from environment variables, files or secret managers, and the secrets
configuration source loading them into the configuration.

| Example | Shows | Needs |
|---|---|---|
| [stores](stores) | the env and file stores: key naming (`path#field`), `Get` and `GetMap`, driver defaults, `secrets.ErrNotFound` and `secrets.ErrInvalidKey` | nothing |
| [source](source) | the secrets configuration source: the default `secrets` source and an extra one at `config.SourceConfigPath`, replacing placeholder values with secrets at boot | nothing |
| [vault](vault) | the HashiCorp Vault KV v2 store, and loading a Vault secret into the configuration | `FLAM_EXAMPLE_VAULT_ADDR` (and `VAULT_TOKEN`) |
| [aws](aws) | the AWS Secrets Manager store (or LocalStack), and loading a secret into the configuration | `FLAM_EXAMPLE_AWSSM_SECRET` (and the AWS SDK variables) |
| [gcp](gcp) | the Google Cloud Secret Manager store (or an emulator), and loading a secret into the configuration | `FLAM_EXAMPLE_GCPSM_PROJECT` (and Application Default Credentials) |

```
go run ./examples/secrets/stores
go run ./examples/secrets/source
```

The vault, aws and gcp examples print how to run them and exit when their
environment variable is not set; their header comments give the full
commands, such as a Vault or LocalStack container to start.
