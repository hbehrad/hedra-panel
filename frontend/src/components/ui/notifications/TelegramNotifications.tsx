import { InputNumber } from 'antd';
import {
  CloudServerOutlined,
  ThunderboltOutlined,
  DesktopOutlined,
  DashboardOutlined,
  SafetyOutlined,
  TeamOutlined,
} from '@ant-design/icons';
import type { AllSetting } from '@/models/setting';
import { ClientTrafficRule } from './ClientTrafficRule';
import { NotificationLayout } from './NotificationLayout';
import { NotificationGroup } from './NotificationGroup';
import type { NotificationGroupConfig } from './types';

const GROUPS: NotificationGroupConfig[] = [
  {
    icon: <CloudServerOutlined aria-hidden />,
    title: 'eventGroupOutbound',
    events: [
      {
        key: 'outbound.down',
        label: 'eventOutboundDown',
        settingKey: 'outboundDownThreshold',
        hint: 'eventDownThresholdHint',
        extra: ({ value, onChange, ariaLabel }) => (
          <InputNumber
            size="small"
            min={1}
            max={100}
            value={value}
            onChange={onChange}
            aria-label={ariaLabel}
            style={{ width: 80 }}
          />
        ),
      },
      { key: 'outbound.up', label: 'eventOutboundUp', settingKey: '' },
    ],
  },
  {
    icon: <ThunderboltOutlined aria-hidden />,
    title: 'eventGroupXray',
    events: [{ key: 'xray.crash', label: 'eventXrayCrash', settingKey: '' }],
  },
  {
    icon: <DesktopOutlined aria-hidden />,
    title: 'eventGroupNode',
    events: [
      {
        key: 'node.down',
        label: 'eventNodeDown',
        settingKey: 'nodeDownThreshold',
        hint: 'eventDownThresholdHint',
        extra: ({ value, onChange, ariaLabel }) => (
          <InputNumber
            size="small"
            min={1}
            max={100}
            value={value}
            onChange={onChange}
            aria-label={ariaLabel}
            style={{ width: 80 }}
          />
        ),
      },
      { key: 'node.up', label: 'eventNodeUp', settingKey: '' },
    ],
  },
  {
    icon: <TeamOutlined aria-hidden />,
    title: 'eventGroupClient',
    events: [
      {
        key: 'client.traffic.high',
        label: 'eventClientTrafficHigh',
        settingKey: '',
        rule: (props) => <ClientTrafficRule {...props} />,
      },
    ],
  },
  {
    icon: <DashboardOutlined aria-hidden />,
    title: 'eventGroupSystem',
    events: [
      {
        key: 'cpu.high',
        label: 'eventCPUHigh',
        settingKey: 'tgCpu',
        extra: ({ value, onChange, ariaLabel }) => (
          <InputNumber
            size="small"
            min={0}
            max={100}
            value={value}
            onChange={onChange}
            aria-label={ariaLabel}
            style={{ width: 80 }}
          />
        ),
      },
      {
        key: 'memory.high',
        label: 'eventMemoryHigh',
        settingKey: 'tgMemory',
        extra: ({ value, onChange, ariaLabel }) => (
          <InputNumber
            size="small"
            min={0}
            max={100}
            value={value}
            onChange={onChange}
            aria-label={ariaLabel}
            style={{ width: 80 }}
          />
        ),
      },
    ],
  },
  {
    icon: <SafetyOutlined aria-hidden />,
    title: 'eventGroupSecurity',
    events: [{ key: 'login.attempt', label: 'eventLoginAttempt', settingKey: '' }],
  },
];

export type NotificationsPlatform = 'telegram' | 'bale';

interface Props {
  allSetting: AllSetting;
  updateSetting: (patch: Partial<AllSetting>) => void;
  /** Which bot's event list and thresholds to edit. Defaults to Telegram. */
  platform?: NotificationsPlatform;
}

// Per-platform setting keys: the event list plus the CPU/memory thresholds the
// alert cards write. Everything else (group/event keys) is shared.
const PLATFORM_KEYS: Record<
  NotificationsPlatform,
  {
    events: 'tgEnabledEvents' | 'baleEnabledEvents';
    cpu: 'tgCpu' | 'baleCpu';
    memory: 'tgMemory' | 'baleMemory';
  }
> = {
  telegram: { events: 'tgEnabledEvents', cpu: 'tgCpu', memory: 'tgMemory' },
  bale: { events: 'baleEnabledEvents', cpu: 'baleCpu', memory: 'baleMemory' },
};

export function TelegramNotifications({ allSetting, updateSetting, platform = 'telegram' }: Props) {
  const keys = PLATFORM_KEYS[platform];
  const eventsValue =
    platform === 'bale' ? allSetting.baleEnabledEvents || '' : allSetting.tgEnabledEvents || '';
  const selected = eventsValue
    ? eventsValue
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
    : [];

  function toggle(key: string) {
    const next = selected.includes(key) ? selected.filter((e) => e !== key) : [...selected, key];
    updateSetting({ [keys.events]: next.join(',') } as Partial<AllSetting>);
  }

  function toggleAll(keys2: string[]) {
    const allSelected = keys2.every((v) => selected.includes(v));
    const next = allSelected
      ? selected.filter((v) => !keys2.includes(v))
      : [...new Set([...selected, ...keys2])];
    updateSetting({ [keys.events]: next.join(',') } as Partial<AllSetting>);
  }

  // Remap the shared group config's threshold keys to the selected platform.
  const groups = GROUPS.map((group) => ({
    ...group,
    events: group.events.map((event) => {
      if (event.settingKey === 'tgCpu') return { ...event, settingKey: keys.cpu };
      if (event.settingKey === 'tgMemory') return { ...event, settingKey: keys.memory };
      return event;
    }),
  }));

  return (
    <NotificationLayout>
      {groups.map((group, i) => (
        <NotificationGroup
          key={i}
          config={group}
          selected={selected}
          onToggle={toggle}
          onToggleAll={toggleAll}
          allSetting={allSetting}
          updateSetting={updateSetting}
        />
      ))}
    </NotificationLayout>
  );
}
