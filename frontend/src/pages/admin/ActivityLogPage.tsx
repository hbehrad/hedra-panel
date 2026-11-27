import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Layout } from 'antd';
import { Button, Card, DatePicker, Select, Table, Tag } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import type { RangePickerProps } from 'antd/es/date-picker';
import dayjs, { type Dayjs } from 'dayjs';
import { HttpUtil } from '@/utils';
import type { Msg } from '@/utils';
import AppSidebar from '@/layouts/AppSidebar';

interface ActivityRow {
  id: number;
  actorType: string;
  actorId: number;
  actorName: string;
  action: string;
  targetType: string;
  targetId: number;
  targetName: string;
  groupId: number | null;
  details: string;
  ip: string;
  createdAt: number;
}

interface Group {
  id: number;
  name: string;
}

const ACTION_COLORS: Record<string, string> = {
  'client.create': 'green',
  'client.update': 'blue',
  'client.delete': 'red',
  'client.attach': 'cyan',
  'client.detach': 'orange',
};

export default function ActivityLogPage() {
  const { t } = useTranslation();
  const [rows, setRows] = useState<ActivityRow[]>([]);
  const [total, setTotal] = useState(0);
  const [groups, setGroups] = useState<Group[]>([]);
  const [loading, setLoading] = useState(false);
  const [actionFilter, setActionFilter] = useState<string | undefined>(undefined);
  const [groupFilter, setGroupFilter] = useState<number | undefined>(undefined);
  const [range, setRange] = useState<[Dayjs | null, Dayjs | null] | null>(null);

  const fetchGroups = useCallback(async () => {
    try {
      const msg = await HttpUtil.get<Group[]>('/panel/api/inbounds/groups');
      if (msg.success && msg.obj) setGroups(msg.obj);
    } catch {
      /* silent */
    }
  }, []);

  const fetchLogs = useCallback(async () => {
    setLoading(true);
    try {
      const params: Record<string, string> = { limit: '50' };
      if (actionFilter) params.action = actionFilter;
      if (groupFilter) params.groupId = String(groupFilter);
      if (range?.[0]) params.since = String(range[0].valueOf());
      if (range?.[1]) params.until = String(range[1].endOf('day').valueOf());
      const msg: Msg<{ items: ActivityRow[]; total: number }> = await HttpUtil.post(
        '/panel/api/inbounds/activity',
        params,
        { headers: { 'Content-Type': 'application/json' } },
      );
      if (msg.success && msg.obj) {
        setRows(msg.obj.items || []);
        setTotal(msg.obj.total || 0);
      } else if (!msg.success) {
        message.error(msg.msg || t('somethingWentWrong'));
      }
    } catch {
      message.error(t('somethingWentWrong'));
    } finally {
      setLoading(false);
    }
  }, [actionFilter, groupFilter, range, t]);

  useEffect(() => {
    fetchGroups();
  }, [fetchGroups]);

  useEffect(() => {
    fetchLogs();
  }, [fetchLogs]);

  const columns = [
    { title: t('createdAt'), dataIndex: 'createdAt', key: 'createdAt', width: 170,
      render: (ts: number) => new Date(ts).toLocaleString() },
    { title: t('actor'), key: 'actor', width: 130,
      render: (_: unknown, r: ActivityRow) => (
        <>{r.actorName}<br /><span style={{ opacity: 0.6, fontSize: 12 }}>{r.actorType}</span></>
      ) },
    { title: t('action'), key: 'action', width: 130,
      render: (_: unknown, r: ActivityRow) => <Tag color={ACTION_COLORS[r.action] || 'default'}>{r.action}</Tag> },
    { title: t('target'), key: 'target', width: 220,
      render: (_: unknown, r: ActivityRow) => (
        <>{r.targetName}{r.groupId ? ` · ${groups.find((g) => g.id === r.groupId)?.name ?? `#${r.groupId}`}` : ''}</>
      ) },
    { title: t('details'), dataIndex: 'details', key: 'details', ellipsis: true },
    { title: 'IP', dataIndex: 'ip', key: 'ip', width: 130 },
  ];

  return (
    <Layout className="groups-page">
      <AppSidebar />
      <Layout className="content-shell">
        <Layout.Content id="content-layout" className="content-area">
          <Card>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 16, flexWrap: 'wrap', gap: 8 }}>
              <h2 style={{ margin: 0 }}>{t('activityLog')}</h2>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                <Select
                  allowClear
                  style={{ width: 160 }}
                  placeholder={t('action')}
                  value={actionFilter}
                  onChange={setActionFilter}
                  options={[
                    { value: 'client.create', label: t('clientCreate') },
                    { value: 'client.update', label: t('clientUpdate') },
                    { value: 'client.delete', label: t('clientDelete') },
                    { value: 'client.attach', label: t('clientAttach') },
                    { value: 'client.detach', label: t('clientDetach') },
                  ]}
                />
                <Select
                  allowClear
                  style={{ width: 160 }}
                  placeholder={t('groups')}
                  value={groupFilter}
                  onChange={setGroupFilter}
                  options={groups.map((g) => ({ value: g.id, label: g.name }))}
                />
                <DatePicker.RangePicker
                  showTime={false}
                  value={range}
                  onChange={(v) => setRange(v as [Dayjs | null, Dayjs | null] | null)}
                />
                <Button icon={<ReloadOutlined />} onClick={fetchLogs} loading={loading}>{t('refresh')}</Button>
              </div>
            </div>
            <Table
              columns={columns}
              dataSource={rows}
              rowKey="id"
              loading={loading}
              pagination={{ pageSize: 25, total }}
              size="small"
            />
          </Card>
        </Layout.Content>
      </Layout>
    </Layout>
  );
}