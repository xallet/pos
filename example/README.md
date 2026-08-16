# Pocket Examples

Every authored definition in this folder is a Pocket resource.

| File | Demonstrates |
| --- | --- |
| `federated-compose.xallet.yaml` | A multi-container Pocket placed across container engines. |
| `local-browser-automation.xallet.yaml` | Shell bootstrap setup, Homebrew packages, and a container Item. |
| `isolated-linux.xallet.yaml` | A virtualizer Item resolved from the service registry. |
| `terraform-webhook.xallet.yaml` | An organizer Item managing a webhook Item through Terraform. |

YAML Pockets use the portable resource envelope (`apiVersion`, `kind`,
`metadata`, and `spec`) and can be submitted with:

```sh
curl --data-binary @example/local-browser-automation.xallet.yaml \
  -H 'Content-Type: application/yaml' \
  http://127.0.0.1:8240/api/pockets
```

All authored Xallet definitions are YAML. JSON is supported only as the flat
HTTP request representation for programmatic clients; it is not stored as an
example or portable resource file.

`source` values resolve services from the host's configured Xallet registry.
The shell example is intentionally approval-gated: review the bootstrap command
before changing its package `approval` from `required` to `approved`.
