# Telegram Webhook Bot

Portable HTTP bot starter for Xallet deployment targets.

## Targets

- Local preview: `npx wrangler dev`
- Cloudflare Workers: `npx wrangler deploy`
- Vercel: `npx vercel deploy --yes`

This starter only acknowledges Telegram webhook updates. Real bot behavior should validate secrets, call Telegram APIs, and persist state through a target-specific store.
