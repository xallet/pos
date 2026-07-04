import type { VercelRequest, VercelResponse } from '@vercel/node';

type TelegramUpdate = {
  update_id?: number;
  message?: {
    text?: string;
    chat?: {
      id?: number | string;
      username?: string;
    };
  };
};

export default function handler(request: VercelRequest, response: VercelResponse) {
  if (request.method === 'GET') {
    response.status(200).json({
      ok: true,
      service: 'xallet-telegram-webhook-bot',
      target: 'vercel',
    });
    return;
  }

  if (request.method !== 'POST') {
    response.status(405).json({ ok: false, error: 'method_not_allowed' });
    return;
  }

  const update = (request.body ?? {}) as TelegramUpdate;
  response.status(200).json({
    ok: true,
    service: 'xallet-telegram-webhook-bot',
    updateId: update.update_id ?? null,
    chat: update.message?.chat ?? null,
    text: update.message?.text ?? null,
  });
}
