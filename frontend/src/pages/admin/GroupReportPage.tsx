import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Layout } from 'antd';
import { Button, Card, Descriptions, Modal, Statistic, Table, Tag } from 'antd';
import { ReloadOutlined } from '@ant-design/icons';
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

export default function GroupReportPage() {
  const { t } = useTranslation();
  const [rows, setRows] = useState<GroupReport[]>([]);
  const [loading, setLoading] = useState(false);
  const [detail, setDetail] = useState<GroupReport | null>(null);

  const fetchReports = useCallback(async () => {
    setLoading(true);
    try {
      const msg = await HttpUtil.post<GroupReport[]>('/panel/api/inbounds/report/groups', {}, { headers: { 'Content-Type': 'application/json' } });
      if (msg.success && msg.obj) setRows(msg.obj);
      else if (!msg.success) message.error(msg.msg || t('somethingWentWrong'));
    } catch {
      message.error(t('somethingWentWrong'));
    } finally {
      setLoading(false);
    }
  }, [t]);

  useEffect(() => {
    fetchReports();
  }, [fetchReports]);

  const totalUp = rows.reduce((a, r) => a + r.up, 0);
  const totalDown = rows.reduce((a, r) => a + r.down, 0);
  const totalClients = rows.reduce((a, r) => a + r.clientCount, 0);

  const columns = [
    { title: t('name'), dataIndex: 'name', key: 'name' },
    { title: t('desc'), dataIndex: 'description', key: 'description' },
    { title: t('inbounds'), dataIndex: 'inboundCount', key: 'inboundCount', width: 100,
      render: (v: number) => <Tag color="blue">{v}</Tag> },
    { title: t('clients'), dataIndex: 'clientCount', key: 'clientCount', width: 100,
      render: (v: number) => <Tag color="green">{v}</Tag> },
    { title: t('upload'), key: 'up', width: 110, render: (_: unknown, r: GroupReport) => SizeFormatter.formatSize(r.up) },
    { title: t('download'), key: 'down', width: 110, render: (_: unknown, r: GroupReport) => SizeFormatter.formatSize(r.down) },
    { title: t('total'), key: 'total', width: 110, render: (_: unknown, r: GroupReport) => <b>{SizeFormatter.formatSize(r.total)}</b> },
    {
      title: t('status'),
      key: 'status',
      width: 200,
      render: (_: unknown, r: GroupReport) => (
        <>
          {r.depletedCount > 0 && <Tag color="red">{t('depleted')}: {r.depletedCount}</Tag>}
          {r.expiredCount > 0 && <Tag color="orange">{t('expired')}: {r.expiredCount}</Tag>}
          {r.disabledCount > 0 && <Tag color="default">{t('disable')}: {r.disabledCount}</Tag>}
        </>
      ),
    },
    {
      title: t('operate'),
      key: 'op',
      width: 90,
      render: (_: unknown, r: GroupReport) => <Button type="link" size="small" onClick={() => setDetail(r)}>{t('details')}</Button>,
    },
  ];

  return (
    <Layout className="groups-page">
      <AppSidebar />
      <Layout className="content-shell">
        <Layout.Content id="content-layout" className="content-area">
          <Card>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 16 }}>
              <h2 style={{ margin: 0 }}>{t('groupTrafficReport')}</h2>
              <Button icon={<ReloadOutlined />} onClick={fetchReports} loading={loading}>{t('refresh')}</Button>
            </div>
            <Descriptions size="small" column={3} style={{ marginBottom: 16 }}>
              <Descriptions.Item label={t('upload')}>{SizeFormatter.formatSize(totalUp)}</Descriptions.Item>
              <Descriptions.Item label={t('download')}>{SizeFormatter.formatSize(totalDown)}</Descriptions.Item>
              <Descriptions.Item label={t('clients')}>{totalClients}</Descriptions.Item>
            </Descriptions>
            <Table columns={columns} dataSource={rows} rowKey="groupId" loading={loading} pagination={{ pageSize: 25 }} size="small" />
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
            <Descriptions.Item label={t('desc')}>{detail.description || '-'}</Descriptions.Item>
            <Descriptions.Item label={t('inbounds')}>{detail.inboundCount}</Descriptions.Item>
            <Descriptions.Item label={t('clients')}>{detail.clientCount}</Descriptions.Item>
            <Descriptions.Item label={t('upload')}>{SizeFormatter.formatSize(detail.up)}</Descriptions.Item>
            <Descriptions.Item label={t('download')}>{SizeFormatter.formatSize(detail.down)}</Descriptions.Item>
            <Descriptions.Item label={t('total')}>{SizeFormatter.formatSize(detail.total)}</Descriptions.Item>
            <Descriptions.Item label={t('depleted')}>{detail.depletedCount}</Descriptions.Item>
            <Descriptions.Item label={t('expired')}>{detail.expiredCount}</Descriptions.Item>
            <Descriptions.Item label={t('disable')}>{detail.disabledCount}</Descriptions.Item>
          </Descriptions>
        )}
      </Modal>
    </Layout>
  );
}