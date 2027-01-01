import { useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Button, Input, Select, Space, Switch, Tabs } from 'antd';
import { BellOutlined, SendOutlined, SettingOutlined } from '@ant-design/icons';
import { HttpUtil, LanguageManager } from '@/utils';
import type { AllSetting } from '@/models/setting';
import { SettingListItem } from '@/components/ui';
import { TelegramNotifications } from '@/components/ui/notifications/TelegramNotifications';
import { useMediaQuery } from '@/hooks/useMediaQuery';
import { catTabLabel } from './catTabLabel';
import { NotifyTimeField } from './NotifyTimeField';
import SecretInput from './SecretInput';

interface BaleTabProps {
  allSetting: AllSetting;
  updateSetting: (patch: Partial<AllSetting>) => void;
}

// BaleTab configures the Bale bot. It mirrors the Telegram tab but every
// setting is independent: its own enable switch, token, proxy (empty means
// direct, never inherited from Telegram), admin chats, channels, language,
// runtime, backups, events and webhook URL. Bale has no inline mode, so no
// inline-capability probe is shown.
export default function BaleTab({ allSetting, updateSetting }: BaleTabProps) {
  const { t } = useTranslation();
  const { isMobile } = useMediaQuery();
  const [testLoading, setTestLoading] = useState(false);
  const [testResult, setTestResult] = useState<{ success: boolean; msg: string } | null>(null);

  async function handleTestBaleBot() {
    setTestLoading(true);
    setTestResult(null);
    try {
      const res = (await HttpUtil.post('/panel/api/setting/testBaleBot')) as {
        success?: boolean;
        msg?: string;
      };
      setTestResult({ success: !!res.success, msg: res.msg || '' });
    } catch (e: unknown) {
      setTestResult({
        success: false,
        msg: e instanceof Error ? e.message : t('pages.settings.requestFailed'),
      });
    } finally {
      setTestLoading(false);
    }
  }

  const langOptions = useMemo(
    () =>
      LanguageManager.supportedLanguages.map(
        (l: { value: string; name: string; icon: string }) => ({
          value: l.value,
          label: (
            <>
              <span role="img" aria-label={l.name}>
                {l.icon}
              </span>
              &nbsp;&nbsp;<span>{l.name}</span>
            </>
          ),
        }),
      ),
    [],
  );

  return (
    <Tabs
      defaultActiveKey="1"
      items={[
        {
          key: '1',
          label: catTabLabel(
            <SettingOutlined aria-hidden />,
            t('pages.settings.panelSettings'),
            isMobile,
          ),
          children: (
            <>
              <SettingListItem
                paddings="small"
                title={t('pages.settings.baleBotEnable')}
                description={t('pages.settings.baleBotEnableDesc')}
              >
                <Switch
                  checked={allSetting.baleBotEnable}
                  onChange={(v) => updateSetting({ baleBotEnable: v })}
                />
              </SettingListItem>

              <SettingListItem
                paddings="small"
                title={t('pages.settings.baleToken')}
                description={
                  allSetting.hasBaleBotToken && !allSetting.clearBaleBotToken
                    ? t('pages.settings.baleTokenConfigured')
                    : t('pages.settings.baleTokenDesc')
                }
              >
                <SecretInput
                  value={allSetting.baleBotToken}
                  configured={allSetting.hasBaleBotToken}
                  clearArmed={allSetting.clearBaleBotToken}
                  placeholder={t('pages.settings.baleTokenPlaceholder')}
                  onChange={(v) => updateSetting({ baleBotToken: v })}
                  onClearArmedChange={(armed) => updateSetting({ clearBaleBotToken: armed })}
                />
              </SettingListItem>

              <SettingListItem
                paddings="small"
                title={t('pages.settings.baleChatId')}
                description={t('pages.settings.baleChatIdDesc')}
              >
                <Input
                  value={allSetting.baleBotChatId}
                  onChange={(e) => updateSetting({ baleBotChatId: e.target.value })}
                />
              </SettingListItem>

              <SettingListItem paddings="small" title={t('pages.settings.baleBotLanguage')}>
                <Select
                  value={allSetting.baleLang}
                  onChange={(v) => updateSetting({ baleLang: v })}
                  style={{ width: '100%' }}
                  options={langOptions}
                />
              </SettingListItem>

              <SettingListItem
                paddings="small"
                title={t('pages.settings.baleProxy')}
                description={t('pages.settings.baleProxyDesc')}
              >
                <Input
                  value={allSetting.baleBotProxy}
                  placeholder="socks5://127.0.0.1:1060"
                  onChange={(e) => updateSetting({ baleBotProxy: e.target.value })}
                />
              </SettingListItem>

              <SettingListItem
                paddings="small"
                title={t('pages.settings.baleRequiredChannels')}
                description={t('pages.settings.baleRequiredChannelsDesc')}
              >
                <Input.TextArea
                  value={allSetting.baleBotRequiredChannels}
                  placeholder="@channel1, @channel2"
                  autoSize={{ minRows: 2, maxRows: 5 }}
                  onChange={(e) => updateSetting({ baleBotRequiredChannels: e.target.value })}
                />
              </SettingListItem>

              <SettingListItem
                paddings="small"
                title={t('pages.settings.baleAPIServer')}
                description={t('pages.settings.baleAPIServerDesc')}
              >
                <Input
                  value={allSetting.baleBotAPIServer}
                  placeholder="https://tapi.bale.ai"
                  onChange={(e) => updateSetting({ baleBotAPIServer: e.target.value })}
                />
              </SettingListItem>

              <SettingListItem
                paddings="small"
                title={t('pages.settings.baleWebhookUrl')}
                description={t('pages.settings.baleWebhookUrlDesc')}
              >
                <Input
                  value={allSetting.baleWebhookUrl}
                  placeholder="https://panel.example.com"
                  onChange={(e) => updateSetting({ baleWebhookUrl: e.target.value })}
                />
              </SettingListItem>

              <Alert
                type="info"
                showIcon
                style={{ marginTop: 16 }}
                title={t('pages.settings.baleInlineMissing')}
                description={t('pages.settings.baleInlineMissingDesc')}
              />

              <Space orientation="vertical" size={8} style={{ width: '100%', marginTop: 16 }}>
                <Button
                  type="primary"
                  icon={<SendOutlined aria-hidden />}
                  loading={testLoading}
                  onClick={() => {
                    setTestResult(null);
                    void handleTestBaleBot();
                  }}
                >
                  {t('pages.settings.testBaleBot')}
                </Button>
                {testResult && (
                  <Alert
                    type={testResult.success ? 'success' : 'error'}
                    title={testResult.msg}
                    showIcon
                    closable={{ onClose: () => setTestResult(null) }}
                  />
                )}
              </Space>
            </>
          ),
        },
        {
          key: '2',
          label: catTabLabel(
            <BellOutlined aria-hidden />,
            t('pages.settings.notifications'),
            isMobile,
          ),
          children: (
            <>
              <SettingListItem
                paddings="small"
                title={t('pages.settings.baleNotifyTime')}
                description={t('pages.settings.baleNotifyTimeDesc')}
              >
                <NotifyTimeField
                  value={allSetting.baleRunTime}
                  onChange={(v) => updateSetting({ baleRunTime: v })}
                />
              </SettingListItem>
              <SettingListItem
                paddings="small"
                title={t('pages.settings.baleNotifyBackup')}
                description={t('pages.settings.baleNotifyBackupDesc')}
              >
                <Switch
                  checked={allSetting.baleBotBackup}
                  onChange={(v) => updateSetting({ baleBotBackup: v })}
                />
              </SettingListItem>

              <SettingListItem
                paddings="small"
                title={t('pages.settings.baleEventBusNotify')}
                description={t('pages.settings.baleEventBusNotifyDesc')}
              >
                <TelegramNotifications
                  allSetting={allSetting}
                  updateSetting={updateSetting}
                  platform="bale"
                />
              </SettingListItem>
            </>
          ),
        },
      ]}
    />
  );
}
