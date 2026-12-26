import { useCallback, useId, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Layout } from 'antd';
import {
  Button,
  Card,
  Form,
  Input,
  InputNumber,
  Modal,
  Select,
  Space,
  Spin,
  Switch,
  Table,
  Tag,
  message,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { PlusOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { HttpUtil } from '@/utils';
import { useMediaQuery } from '@/hooks/useMediaQuery';
import AppSidebar from '@/layouts/AppSidebar';
import { selectTagRender } from '@/components/form';
import type { InboundGroup } from '@/schemas/inbound';
import './ResellersPage.css';

interface Reseller {
  id: number;
  username: string;
  note: string;
  enable: boolean;
  createdAt: number;
  groupIds: number[];
  clientGroups?: string[];
  telegramId: number;
  discountPercent: number;
}

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } } as const;

export default function ResellersPage() {
  const { t } = useTranslation();
  const { isMobile } = useMediaQuery(991);
  const uid = useId();
  const [messageApi, messageContextHolder] = message.useMessage();
  const queryClient = useQueryClient();
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<Reseller | null>(null);
  const [formUsername, setFormUsername] = useState('');
  const [formPassword, setFormPassword] = useState('');
  const [formNote, setFormNote] = useState('');
  const [formGroups, setFormGroups] = useState<number[]>([]);
  const [formClientGroups, setFormClientGroups] = useState<string[]>([]);
  const [formTelegramId, setFormTelegramId] = useState(0);
  const [formDiscountPercent, setFormDiscountPercent] = useState(0);
  const [formEnable, setFormEnable] = useState(true);

  const resellersQuery = useQuery({
    queryKey: ['resellers'],
    queryFn: async () => {
      try {
        const msg = await HttpUtil.post<Reseller[]>(
          '/panel/api/inbounds/resellers',
          { action: 'list' },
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
  const resellers = useMemo(() => resellersQuery.data ?? [], [resellersQuery.data]);
  const loading = resellersQuery.isFetching;

  const groupsQuery = useQuery({
    queryKey: ['inbound-groups'],
    queryFn: async () => {
      try {
        const msg = await HttpUtil.get<InboundGroup[]>('/panel/api/inbounds/groups');
        return msg.success && msg.obj ? msg.obj : [];
      } catch {
        /* silent */
        return [];
      }
    },
    staleTime: 30_000,
  });
  const groups = useMemo(() => groupsQuery.data ?? [], [groupsQuery.data]);

  const refreshResellers = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: ['resellers'] });
  }, [queryClient]);

  const saveMut = useMutation({
    mutationFn: (payload: Record<string, unknown>) =>
      HttpUtil.post('/panel/api/inbounds/resellers', payload, JSON_HEADERS),
  });

  const deleteMut = useMutation({
    mutationFn: (id: number) =>
      HttpUtil.post('/panel/api/inbounds/resellers', { action: 'delete', id }, JSON_HEADERS),
  });

  const openCreate = () => {
    setEditing(null);
    setFormUsername('');
    setFormPassword('');
    setFormNote('');
    setFormGroups([]);
    setFormClientGroups([]);
    setFormTelegramId(0);
    setFormDiscountPercent(0);
    setFormEnable(true);
    setModalOpen(true);
  };

  const openEdit = (r: Reseller) => {
    setEditing(r);
    setFormUsername(r.username);
    setFormPassword('');
    setFormNote(r.note || '');
    setFormGroups(r.groupIds || []);
    setFormClientGroups(r.clientGroups || []);
    setFormTelegramId(r.telegramId || 0);
    setFormDiscountPercent(r.discountPercent || 0);
    setFormEnable(r.enable);
    setModalOpen(true);
  };

  const handleSave = async () => {
    const username = formUsername.trim();
    if (!username) {
      messageApi.error(t('pages.admin.name'));
      return;
    }
    const payload: Record<string, unknown> = {
      username,
      note: formNote,
      groupIds: formGroups,
      clientGroups: formClientGroups,
      telegramId: formTelegramId,
      discountPercent: formDiscountPercent,
      enable: formEnable,
    };
    if (formPassword.trim()) payload.password = formPassword.trim();
    try {
      const msg = editing
        ? await saveMut.mutateAsync({ action: 'update', id: editing.id, ...payload })
        : await saveMut.mutateAsync({ action: 'create', ...payload });
      if (msg.success) {
        messageApi.success(
          editing ? t('pages.admin.updateSuccess') : t('pages.admin.createSuccess'),
        );
        setModalOpen(false);
        refreshResellers();
      } else {
        messageApi.error(msg.msg || t('pages.admin.somethingWentWrong'));
      }
    } catch (e) {
      const err = e as { response?: { data?: { msg?: string } }; message?: string };
      messageApi.error(
        err.response?.data?.msg || err.message || t('pages.admin.somethingWentWrong'),
      );
    }
  };

  const handleDelete = async (id: number) => {
    try {
      const msg = await deleteMut.mutateAsync(id);
      if (msg.success) {
        messageApi.success(t('pages.admin.deleteSuccess'));
        refreshResellers();
      } else {
        messageApi.error(msg.msg || t('pages.admin.somethingWentWrong'));
      }
    } catch {
      messageApi.error(t('pages.admin.somethingWentWrong'));
    }
  };

  const columns: ColumnsType<Reseller> = [
    { title: t('pages.admin.name'), dataIndex: 'username', key: 'username' },
    { title: t('pages.admin.desc'), dataIndex: 'note', key: 'note', responsive: ['xl'] },
    {
      title: t('pages.admin.groups'),
      key: 'groups',
      render: (_: unknown, r: Reseller) => (
        <>
          {r.groupIds.map((gid) => (
            <Tag key={gid} color="blue" style={{ marginBottom: 2 }}>
              {groups.find((g) => g.id === gid)?.name || gid}
            </Tag>
          ))}
          {(r.clientGroups || []).map((cg) => (
            <Tag key={`cg-${cg}`} color="purple" style={{ marginBottom: 2 }}>
              {cg}
            </Tag>
          ))}
        </>
      ),
    },
    {
      title: t('pages.admin.discountPercent'),
      dataIndex: 'discountPercent',
      key: 'discountPercent',
      render: (value: number) => `${value || 0}%`,
    },
    {
      title: t('enable'),
      dataIndex: 'enable',
      key: 'enable',
      render: (v: boolean) =>
        v ? (
          <Tag color="success">{t('enable')}</Tag>
        ) : (
          <Tag color="error">{t('pages.admin.disable')}</Tag>
        ),
    },
    {
      title: t('pages.admin.createdAt'),
      dataIndex: 'createdAt',
      key: 'createdAt',
      responsive: ['xl'],
      render: (ts: number) => new Date(ts).toLocaleString(),
    },
    {
      title: t('pages.admin.operate'),
      key: 'op',
      render: (_: unknown, r: Reseller) => (
        <div style={{ display: 'flex', gap: 8 }}>
          <Button type="link" size="small" onClick={() => openEdit(r)}>
            {t('edit')}
          </Button>
          <Button type="link" danger size="small" onClick={() => handleDelete(r.id)}>
            {t('delete')}
          </Button>
        </div>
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
                flexWrap: 'wrap',
                gap: 8,
                justifyContent: 'space-between',
                alignItems: 'center',
                marginBottom: 16,
              }}
            >
              <h2 style={{ margin: 0 }}>{t('pages.admin.resellers')}</h2>
              <Button type="primary" icon={<PlusOutlined aria-hidden />} onClick={openCreate}>
                {t('pages.admin.createReseller')}
              </Button>
            </div>
            {!isMobile ? (
              <Table
                columns={columns}
                dataSource={resellers}
                rowKey="id"
                loading={loading}
                size="small"
                scroll={{ x: 'max-content' }}
                pagination={{ pageSize: 20 }}
              />
            ) : (
              <Spin aria-live="off" spinning={loading}>
                <div className="reseller-cards">
                  {resellers.length === 0 ? (
                    <div className="reseller-cards-empty">{t('noData')}</div>
                  ) : (
                    resellers.map((r) => (
                      <div className="reseller-card" key={r.id}>
                        <div className="reseller-card-head">
                          <span className="reseller-card-name">{r.username}</span>
                          <Tag color={r.enable ? 'success' : 'error'}>
                            {r.enable ? t('enable') : t('pages.admin.disable')}
                          </Tag>
                          <Tag color="gold">{r.discountPercent || 0}%</Tag>
                        </div>
                        {r.note && <div className="reseller-card-note">{r.note}</div>}
                        <div className="reseller-card-tags">
                          {r.groupIds.map((gid) => (
                            <Tag key={gid} color="blue">
                              {groups.find((g) => g.id === gid)?.name || gid}
                            </Tag>
                          ))}
                          {(r.clientGroups || []).map((cg) => (
                            <Tag key={`cg-${cg}`} color="purple">
                              {cg}
                            </Tag>
                          ))}
                        </div>
                        <div className="reseller-card-foot">
                          <span className="reseller-card-date">
                            {t('pages.admin.createdAt')}: {new Date(r.createdAt).toLocaleString()}
                          </span>
                          <Space size={4}>
                            <Button type="link" size="small" onClick={() => openEdit(r)}>
                              {t('edit')}
                            </Button>
                            <Button
                              type="link"
                              danger
                              size="small"
                              onClick={() => handleDelete(r.id)}
                            >
                              {t('delete')}
                            </Button>
                          </Space>
                        </div>
                      </div>
                    ))
                  )}
                </div>
              </Spin>
            )}
          </Card>
        </Layout.Content>
      </Layout>

      <Modal
        title={editing ? t('pages.admin.editReseller') : t('pages.admin.createReseller')}
        open={modalOpen}
        onCancel={() => setModalOpen(false)}
        onOk={handleSave}
        confirmLoading={saveMut.isPending}
        okText={editing ? t('save') : t('create')}
        cancelText={t('cancel')}
        destroyOnHidden
        width={600}
        centered
        styles={{
          wrapper: { maxHeight: '100vh', overflow: 'hidden' },
          body: {
            maxHeight: 'calc(100vh - 160px)',
            overflowY: 'auto',
            overflowX: 'hidden',
            paddingBottom: 80,
          },
          footer: {
            display: 'flex',
            flexDirection: 'row',
            alignItems: 'center',
            gap: 8,
            padding: '12px 24px',
            borderTop: '1px solid var(--ant-color-border)',
            background: 'var(--ant-color-bg-container)',
          },
        }}
      >
        <Form layout="vertical" style={{ marginTop: 16 }}>
          <Form.Item label={t('pages.admin.name')} required htmlFor={`${uid}-username`}>
            <Input
              id={`${uid}-username`}
              value={formUsername}
              onChange={(e) => setFormUsername(e.target.value)}
              maxLength={64}
            />
          </Form.Item>
          <Form.Item
            label={editing ? t('pages.admin.passwordKeep') : t('password')}
            required={!editing}
            htmlFor={`${uid}-password`}
          >
            <Input.Password
              id={`${uid}-password`}
              value={formPassword}
              onChange={(e) => setFormPassword(e.target.value)}
              placeholder={editing ? '••••••' : ''}
            />
          </Form.Item>
          <Form.Item label={t('pages.admin.desc')} htmlFor={`${uid}-note`}>
            <Input
              id={`${uid}-note`}
              value={formNote}
              onChange={(e) => setFormNote(e.target.value)}
            />
          </Form.Item>
          <Form.Item label={t('pages.admin.groups')} htmlFor={`${uid}-groups`}>
            <Select
              id={`${uid}-groups`}
              mode="multiple"
              tagRender={selectTagRender}
              value={formGroups}
              onChange={setFormGroups}
              placeholder={t('pages.admin.selectGroups')}
              options={groups.map((g) => ({ value: g.id, label: `${g.name} (${g.inboundCount})` }))}
            />
          </Form.Item>
          <Form.Item
            label={t('pages.clients.group')}
            htmlFor={`${uid}-client-groups`}
            tooltip={t('pages.admin.clientGroupsHint')}
          >
            <Select
              id={`${uid}-client-groups`}
              mode="tags"
              tagRender={selectTagRender}
              value={formClientGroups}
              onChange={setFormClientGroups}
              placeholder={t('pages.admin.selectClientGroups')}
              tokenSeparators={[',']}
            />
          </Form.Item>
          <Form.Item label={t('pages.clients.telegramId')} htmlFor={`${uid}-telegram-id`}>
            <InputNumber
              id={`${uid}-telegram-id`}
              style={{ width: '100%' }}
              min={0}
              precision={0}
              value={formTelegramId}
              onChange={(value) => setFormTelegramId(value ?? 0)}
              placeholder={t('pages.clients.telegramIdPlaceholder')}
            />
          </Form.Item>
          <Form.Item label={t('pages.admin.discountPercent')} htmlFor={`${uid}-discount-percent`}>
            <InputNumber
              id={`${uid}-discount-percent`}
              style={{ width: '100%' }}
              min={0}
              max={100}
              precision={0}
              value={formDiscountPercent}
              onChange={(value) => setFormDiscountPercent(value ?? 0)}
              addonAfter="%"
            />
          </Form.Item>
          <Form.Item label={t('enable')} htmlFor={`${uid}-enable`}>
            <Switch id={`${uid}-enable`} checked={formEnable} onChange={setFormEnable} />
          </Form.Item>
        </Form>
      </Modal>
    </Layout>
  );
}
