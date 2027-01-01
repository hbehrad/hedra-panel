import { describe, expect, it } from 'vitest';
import { AllSetting } from '@/models/setting';

describe('Bale proxy settings round trip', () => {
  it('keeps baleBotProxy when another Bale setting is edited and saved', () => {
    const proxy = 'socks5://user:pass@127.0.0.1:1080';
    const loaded = new AllSetting({
      baleBotProxy: proxy,
      baleBotToken: 'old-token',
      baleBotRequiredChannels: '@channel1,@channel2',
    });
    expect(loaded.baleBotProxy).toBe(proxy);

    const edited = new AllSetting(loaded);
    edited.baleBotToken = 'new-token';
    const savePayload = { ...edited };
    expect(savePayload.baleBotProxy).toBe(proxy);
    expect(savePayload.baleBotRequiredChannels).toBe('@channel1,@channel2');

    const loadedAgain = new AllSetting(savePayload);
    expect(loadedAgain.baleBotProxy).toBe(proxy);
    expect(loadedAgain.baleBotRequiredChannels).toBe('@channel1,@channel2');
  });

  it('never inherits the Telegram proxy into the Bale proxy', () => {
    const loaded = new AllSetting({
      tgBotProxy: 'socks5://127.0.0.1:1060',
      baleBotProxy: '',
    });
    expect(loaded.baleBotProxy).toBe('');
    expect(loaded.tgBotProxy).toBe('socks5://127.0.0.1:1060');

    // Editing any Telegram setting must leave the empty Bale proxy empty.
    const edited = new AllSetting(loaded);
    edited.tgBotToken = 'rotated';
    expect(edited.baleBotProxy).toBe('');
  });

  it('clamps the Bale CPU/memory thresholds like the Telegram ones', () => {
    const loaded = new AllSetting({ baleCpu: 250, baleMemory: -5 });
    expect(loaded.baleCpu).toBe(100);
    expect(loaded.baleMemory).toBe(0);
  });
});
