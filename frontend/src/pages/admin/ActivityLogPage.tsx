import { useCallback, useId, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Layout } from 'antd';
import { Button, Card, DatePicker, Select, Table, Tag, message } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import type { Dayjs } from 'dayjs';
import { useQuery } from '@tanstack/react-query';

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

interface ActivityPage {
  items: ActivityRow[];
  total: number;
}

const ACTION_COLORS: Record<string, string> = {
  'client.create': 'green',
  'client.update': 'blue',
  'client.delete': 'red',
  'client.attach': 'cyan',
  'client.detach': 'orange',
};

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } } as const;

export default function ActivityLogPage() {
  const { t } = useTranslation();
  const uid = useId();
  const [messageApi, messageContextHolder] = message.useMessage();
  const [actionFilter, setActionFilter] = useState<string | undefined>(undefined);
  const [groupFilter, setGroupFilter] = useState<number | undefined>(undefined);
  const [range, setRange] = useState<[Dayjs | null, Dayjs | null] | null>(null);

  const groupsQuery = useQuery({
    queryKey: ['activity', 'groups'],
    queryFn: async () => {
      const msg = await HttpUtil.get<Group[]>('/panel/api/inbounds/groups');
      return msg.success && msg.obj ? msg.obj : [];
    },
    staleTime: 30_000,
  });
  const groups = useMemo(() => groupsQuery.data ?? [], [groupsQuery.data]);

  const logsQuery = useQuery({
    queryKey: [
      'activity',
      'logs',
      actionFilter,
      groupFilter,
      range?.[0]?.valueOf(),
      range?.[1]?.valueOf(),
    ],
    queryFn: async () => {
      const params: Record<string, string> = { limit: '50' };
      if (actionFilter) params.action = actionFilter;
      if (groupFilter) params.groupId = String(groupFilter);
      if (range?.[0]) params.since = String(range[0].valueOf());
      if (range?.[1]) params.until = String(range[1].endOf('day').valueOf());
      const msg: Msg<ActivityPage> = await HttpUtil.post(
        '/panel/api/inbounds/activity',
        params,
        JSON_HEADERS,
      );
      if (!msg.success) {
        messageApi.error(msg.msg || t('pages.admin.somethingWentWrong'));
        return { items: [], total: 0 };
      }
      return msg.obj ?? { items: [], total: 0 };
    },
    staleTime: 10_000,
  });

  const rows = useMemo(() => logsQuery.data?.items ?? [], [logsQuery.data]);
  const total = logsQuery.data?.total ?? 0;
  const loading = logsQuery.isFetching;

  const refresh = useCallback(() => {
    void logsQuery.refetch();
  }, [logsQuery]);

  const columns = [
    {
      title: t('pages.admin.createdAt'),
      dataIndex: 'createdAt',
      key: 'createdAt',
      width: 170,
      render: (ts: number) => new Date(ts).toLocaleString(),
    },
    {
      title: t('pages.admin.actor'),
      key: 'actor',
      width: 130,
      render: (_: unknown, r: ActivityRow) => (
        <>
          {r.actorName}
          <br />
          <span style={{ opacity: 0.6, fontSize: 12 }}>{r.actorType}</span>
        </>
      ),
    },
    {
      title: t('pages.admin.action'),
      key: 'action',
      width: 130,
      render: (_: unknown, r: ActivityRow) => (
        <Tag color={ACTION_COLORS[r.action] || 'default'}>{r.action}</Tag>
      ),
    },
    {
      title: t('pages.admin.target'),
      key: 'target',
      width: 220,
      render: (_: unknown, r: ActivityRow) => (
        <>
          {r.targetName}
          {r.groupId ? ` · ${groups.find((g) => g.id === r.groupId)?.name ?? `#${r.groupId}`}` : ''}
        </>
      ),
    },
    { title: t('pages.admin.details'), dataIndex: 'details', key: 'details', ellipsis: true },
    { title: 'IP', dataIndex: 'ip', key: 'ip', width: 130 },
  ];

  return (
    <Layout className="groups-page">
      {messageContextHolder}
      <AppSidebar />
      <Layout className="content-shell">
        <Layout.Content id="content-layout" className="content-area">
          <Card>
            <div
              style={{
                display: 'flex',
                justifyContent: 'space-between',
                alignItems: 'center',
                marginBottom: 16,
                flexWrap: 'wrap',
                gap: 8,
              }}
            >
              <h2 style={{ margin: 0 }}>{t('pages.admin.activityLog')}</h2>
              <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
                <Select
                  id={`${uid}-action-filter`}
                  aria-label={t('pages.admin.action')}
                  allowClear
                  style={{ width: 160 }}
                  placeholder={t('pages.admin.action')}
                  value={actionFilter}
                  onChange={setActionFilter}
                  options={[
                    { value: 'client.create', label: t('pages.admin.clientCreate') },
                    { value: 'client.update', label: t('pages.admin.clientUpdate') },
                    { value: 'client.delete', label: t('pages.admin.clientDelete') },
                    { value: 'client.attach', label: t('pages.admin.clientAttach') },
                    { value: 'client.detach', label: t('pages.admin.clientDetach') },
                  ]}
                />
                <Select
                  id={`${uid}-group-filter`}
                  aria-label={t('pages.admin.groups')}
                  allowClear
                  style={{ width: 160 }}
                  placeholder={t('pages.admin.groups')}
                  value={groupFilter}
                  onChange={setGroupFilter}
                  options={groups.map((g) => ({ value: g.id, label: g.name }))}
                />
                <DatePicker.RangePicker
                  id={`${uid}-date-range`}
                  aria-label={t('pages.admin.createdAt')}
                  showTime={false}
                  value={range}
                  onChange={(v) => setRange(v as [Dayjs | null, Dayjs | null] | null)}
                />
                <Button icon={<ReloadOutlined aria-hidden />} onClick={refresh} loading={loading}>
                  {t('pages.admin.refresh')}
                </Button>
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
