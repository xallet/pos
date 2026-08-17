# WhatsApp Account Linker

This is a one-shot Xallet workload for linking a WhatsApp account through the
long-running `whatsapp-headless` adapter.

It requests a WhatsApp pairing code and prints the code to stdout. The
workload does not own the WhatsApp session or run the adapter; the
`whatsapp-headless` workload owns that persistent state.

## Run locally

Start the `whatsapp-headless` service, then run:

```sh
python3 infra/workloads/whatsapp-account-linker/link_whatsapp.py \
  --phone 628912345678 \
  --base-url http://localhost:3003
```

The URL and Basic Auth values can also be supplied with:

- `WHATSAPP_HEADLESS_URL`
- `WHATSAPP_HEADLESS_USER`
- `WHATSAPP_HEADLESS_PASSWORD`

The registry entry is `whatsapp-account-linker`. Its capability is
`account.link`, while `request_pair_code` is the current WhatsApp-specific
command exposed by the workload.
