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

export default {
  async fetch(request: Request): Promise<Response> {
    if (request.method === 'GET') {
      return json({
        ok: true,
        service: 'xallet-telegram-webhook-bot',
        target: 'cloudflare-worker',
      });
    }

    if (request.method !== 'POST') {
      return json({ ok: false, error: 'method_not_allowed' }, 405);
    }

    const update = (await request.json().catch(() => ({}))) as TelegramUpdate;

    return json({
      ok: true,
      service: 'xallet-telegram-webhook-bot',
      updateId: update.update_id ?? null,
      chat: update.message?.chat ?? null,
      text: update.message?.text ?? null,
    });
  },
};

function json(payload: unknown, status = 200) {
  return new Response(JSON.stringify(payload), {
    status,
    headers: {
      'content-type': 'application/json; charset=utf-8',
    },
  });
}
