import { useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Layout } from 'antd';
import { Button, Card, Descriptions, Modal, Table, Tag, message } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
import { useQuery } from '@tanstack/react-query';

import { HttpUtil, SizeFormatter } from '@/utils';
import AppSidebar from '@/layouts/AppSidebar';

interface GroupReport {
  groupId: number;
  name: string;
  description: string;
  inboundCount: number;
  clientCount: number;
  up: number;
  down: number;
  total: number;
  depletedCount: number;
  expiredCount: number;
  disabledCount: number;
}

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } } as const;

export default function GroupReportPage() {
  const { t } = useTranslation();
  const [messageApi, messageContextHolder] = message.useMessage();
  const [detail, setDetail] = useState<GroupReport | null>(null);

  const reportsQuery = useQuery({
    queryKey: ['group-traffic-report'],
    queryFn: async () => {
      try {
        const msg = await HttpUtil.post<GroupReport[]>(
          '/panel/api/inbounds/report/groups',
          {},
          JSON_HEADERS,
        );
        if (!msg.success) {
          messageApi.error(msg.msg || t('pages.admin.somethingWentWrong'));
          return [];
        }
        return msg.obj ?? [];
      } catch {
        messageApi.error(t('pages.admin.somethingWentWrong'));
        return [];
      }
    },
    staleTime: 10_000,
  });

  const rows = useMemo(() => reportsQuery.data ?? [], [reportsQuery.data]);
  const loading = reportsQuery.isFetching;

  const fetchReports = useCallback(() => {
    void reportsQuery.refetch();
  }, [reportsQuery]);

  const totalUp = rows.reduce((a, r) => a + r.up, 0);
  const totalDown = rows.reduce((a, r) => a + r.down, 0);
  const totalClients = rows.reduce((a, r) => a + r.clientCount, 0);

  const columns = [
    { title: t('pages.admin.name'), dataIndex: 'name', key: 'name' },
    { title: t('pages.admin.desc'), dataIndex: 'description', key: 'description' },
    {
      title: t('pages.admin.inbounds'),
      dataIndex: 'inboundCount',
      key: 'inboundCount',
      width: 100,
      render: (v: number) => <Tag color="blue">{v}</Tag>,
    },
    {
      title: t('pages.admin.clients'),
      dataIndex: 'clientCount',
      key: 'clientCount',
      width: 100,
      render: (v: number) => <Tag color="green">{v}</Tag>,
    },
    {
      title: t('pages.admin.upload'),
      key: 'up',
      width: 110,
      render: (_: unknown, r: GroupReport) => SizeFormatter.sizeFormat(r.up),
    },
    {
      title: t('pages.admin.download'),
      key: 'down',
      width: 110,
      render: (_: unknown, r: GroupReport) => SizeFormatter.sizeFormat(r.down),
    },
    {
      title: t('pages.admin.total'),
      key: 'total',
      width: 110,
      render: (_: unknown, r: GroupReport) => <b>{SizeFormatter.sizeFormat(r.total)}</b>,
    },
    {
      title: t('pages.admin.status'),
      key: 'status',
      width: 200,
      render: (_: unknown, r: GroupReport) => (
        <>
          {r.depletedCount > 0 && (
            <Tag color="red">
              {t('pages.admin.depleted')}: {r.depletedCount}
            </Tag>
          )}
          {r.expiredCount > 0 && (
            <Tag color="orange">
              {t('pages.admin.expired')}: {r.expiredCount}
            </Tag>
          )}
          {r.disabledCount > 0 && (
            <Tag color="default">
              {t('pages.admin.disable')}: {r.disabledCount}
            </Tag>
          )}
        </>
      ),
    },
    {
      title: t('pages.admin.operate'),
      key: 'op',
      width: 90,
      render: (_: unknown, r: GroupReport) => (
        <Button type="link" size="small" onClick={() => setDetail(r)}>
          {t('pages.admin.details')}
        </Button>
      ),
    },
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
              }}
            >
              <h2 style={{ margin: 0 }}>{t('pages.admin.groupTrafficReport')}</h2>
              <Button
                icon={<ReloadOutlined aria-hidden />}
                onClick={fetchReports}
                loading={loading}
              >
                {t('pages.admin.refresh')}
              </Button>
            </div>
            <Descriptions size="small" column={3} style={{ marginBottom: 16 }}>
              <Descriptions.Item label={t('pages.admin.upload')}>
                {SizeFormatter.sizeFormat(totalUp)}
              </Descriptions.Item>
              <Descriptions.Item label={t('pages.admin.download')}>
                {SizeFormatter.sizeFormat(totalDown)}
              </Descriptions.Item>
              <Descriptions.Item label={t('pages.admin.clients')}>{totalClients}</Descriptions.Item>
            </Descriptions>
            <Table
              columns={columns}
              dataSource={rows}
              rowKey="groupId"
              loading={loading}
              pagination={{ pageSize: 25 }}
              size="small"
            />
          </Card>
        </Layout.Content>
      </Layout>

      <Modal
        title={detail ? detail.name : ''}
        open={!!detail}
        onCancel={() => setDetail(null)}
        footer={null}
      >
        {detail && (
          <Descriptions column={1} bordered size="small">
            <Descriptions.Item label={t('pages.admin.desc')}>
              {detail.description || '-'}
            </Descriptions.Item>
            <Descriptions.Item label={t('pages.admin.inbounds')}>
              {detail.inboundCount}
            </Descriptions.Item>
            <Descriptions.Item label={t('pages.admin.clients')}>
              {detail.clientCount}
            </Descriptions.Item>
            <Descriptions.Item label={t('pages.admin.upload')}>
              {SizeFormatter.sizeFormat(detail.up)}
            </Descriptions.Item>
            <Descriptions.Item label={t('pages.admin.download')}>
              {SizeFormatter.sizeFormat(detail.down)}
            </Descriptions.Item>
            <Descriptions.Item label={t('pages.admin.total')}>
              {SizeFormatter.sizeFormat(detail.total)}
            </Descriptions.Item>
            <Descriptions.Item label={t('pages.admin.depleted')}>
              {detail.depletedCount}
            </Descriptions.Item>
            <Descriptions.Item label={t('pages.admin.expired')}>
              {detail.expiredCount}
            </Descriptions.Item>
            <Descriptions.Item label={t('pages.admin.disable')}>
              {detail.disabledCount}
            </Descriptions.Item>
          </Descriptions>
        )}
      </Modal>
    </Layout>
  );
}
