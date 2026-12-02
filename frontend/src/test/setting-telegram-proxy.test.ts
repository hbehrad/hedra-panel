import { describe, expect, it } from 'vitest';
import { AllSetting } from '@/models/setting';

describe('Telegram proxy settings round trip', () => {
  it('keeps tgBotProxy when another Telegram setting is edited and saved', () => {
    const proxy = 'socks5://user:pass@127.0.0.1:1060';
    const loaded = new AllSetting({ tgBotProxy: proxy, tgBotToken: 'old-token' });
    expect(loaded.tgBotProxy).toBe(proxy);

    const edited = new AllSetting(loaded);
    edited.tgBotToken = 'new-token';
    const savePayload = { ...edited };
    expect(savePayload.tgBotProxy).toBe(proxy);

    const loadedAgain = new AllSetting(savePayload);
    expect(loadedAgain.tgBotProxy).toBe(proxy);
  });
});
