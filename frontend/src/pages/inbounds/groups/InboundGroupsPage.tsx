import { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Layout } from 'antd';
import {
  Button,
  Card,
  Form,
  Input,
  Modal,
  Select,
  Table,
  Tag,
  message,
} from 'antd';
import { PlusOutlined } from '@ant-design/icons';
import { HttpUtil } from '@/utils';
import type { Msg } from '@/utils';
import AppSidebar from '@/layouts/AppSidebar';
import { useReseller } from '@/hooks/useReseller';

interface InboundGroup {
  id: number;
  name: string;
  description: string;
  inboundCount: number;
  createdAt: number;
  updatedAt: number;
}

interface Inbound {
  id: number;
  remark: string;
  tag: string;
  port: number;
  protocol: string;
}

interface Client {
  id: number;
  email: string;
  enable: boolean;
}

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } } as const;

type DrawerMode = 'closed' | 'create' | 'edit' | 'inbounds' | 'clients';

export default function InboundGroupsPage() {
  const { t } = useTranslation();
  const { isReseller } = useReseller();
  const [groups, setGroups] = useState<InboundGroup[]>([]);
  const [inbounds, setInbounds] = useState<Inbound[]>([]);
  const [clients, setClients] = useState<Client[]>([]);
  const [loading, setLoading] = useState(false);
  const [mode, setMode] = useState<DrawerMode>('closed');
  const [editing, setEditing] = useState<InboundGroup | null>(null);

  // Form state
  const [formName, setFormName] = useState('');
  const [formDesc, setFormDesc] = useState('');

  // Inbound management state
  const [groupInbounds, setGroupInbounds] = useState<Inbound[]>([]);
  const [availInbounds, setAvailInbounds] = useState<Inbound[]>([]);
  const [selInbounds, setSelInbounds] = useState<number[]>([]);

  // Client management state
  const [groupClients, setGroupClients] = useState<Client[]>([]);
  const [availClients, setAvailClients] = useState<Client[]>([]);
  const [selClients, setSelClients] = useState<number[]>([]);

  const fetchGroups = useCallback(async () => {
    setLoading(true);
    try {
      const msg = await HttpUtil.get<InboundGroup[]>('/panel/api/inbounds/groups');
      if (msg.success && msg.obj) setGroups(msg.obj);
      else if (!msg.success) message.error(msg.msg || t('somethingWentWrong'));
    } catch {
      message.error(t('somethingWentWrong'));
    } finally {
      setLoading(false);
    }
  }, [t]);

  const fetchInbounds = useCallback(async () => {
    try {
      const msg = await HttpUtil.get<Inbound[]>('/panel/api/inbounds/list/slim');
      if (msg.success && msg.obj) setInbounds(msg.obj);
    } catch {
      /* silent */
    }
  }, []);

  const fetchClients = useCallback(async () => {
    try {
      const msg = await HttpUtil.get<Client[]>('/panel/api/clients/list');
      if (msg.success && msg.obj) setClients(msg.obj);
    } catch {
      /* silent */
    }
  }, []);

  useEffect(() => {
    fetchGroups();
    fetchInbounds();
    fetchClients();
  }, [fetchGroups, fetchInbounds, fetchClients]);

  const openCreate = () => {
    setFormName('');
    setFormDesc('');
    setEditing(null);
    setMode('create');
  };

  const openEdit = (group: InboundGroup) => {
    setFormName(group.name);
    setFormDesc(group.description || '');
    setEditing(group);
    setMode('edit');
  };

  const openInbounds = async (group: InboundGroup) => {
    setEditing(group);
    setMode('inbounds');
    try {
      const msg = await HttpUtil.get<Inbound[]>(`/panel/api/inbounds/groups/${group.id}/inbounds`);
      if (msg.success && msg.obj) {
        setGroupInbounds(msg.obj);
        const ids = new Set(msg.obj.map((i) => i.id));
        setAvailInbounds(inbounds.filter((i) => !ids.has(i.id)));
      } else {
        message.error(msg.msg || t('somethingWentWrong'));
      }
    } catch {
      message.error(t('somethingWentWrong'));
    }
    setSelInbounds([]);
  };

  const openClients = async (group: InboundGroup) => {
    setEditing(group);
    setMode('clients');
    try {
      const msg = await HttpUtil.get<Client[]>(`/panel/api/inbounds/groups/${group.id}/clients`);
      if (msg.success && msg.obj) {
        setGroupClients(msg.obj);
        const ids = new Set(msg.obj.map((c) => c.id));
        setAvailClients(clients.filter((c) => !ids.has(c.id) && c.enable));
      } else {
        message.error(msg.msg || t('somethingWentWrong'));
      }
    } catch {
      message.error(t('somethingWentWrong'));
    }
    setSelClients([]);
  };

  const closeModal = () => {
    setMode('closed');
    setEditing(null);
  };

  const handleSave = async () => {
    const name = formName.trim();
    if (!name) {
      message.error(t('name'));
      return;
    }
    const payload = { name, description: formDesc };
    try {
      const msg =
        mode === 'create'
          ? await HttpUtil.post<InboundGroup>('/panel/api/inbounds/groups', payload, JSON_HEADERS)
          : await HttpUtil.post<InboundGroup>(`/panel/api/inbounds/groups/${editing!.id}`, payload, JSON_HEADERS);
      if (msg.success) {
        message.success(t(mode === 'create' ? 'createSuccess' : 'updateSuccess'));
        closeModal();
        fetchGroups();
      } else {
        message.error(msg.msg || t('somethingWentWrong'));
      }
    } catch (e) {
      const err = e as { response?: { data?: { msg?: string } }; message?: string };
      message.error(err.response?.data?.msg || err.message || t('somethingWentWrong'));
    }
  };

  const handleDelete = async (id: number) => {
    try {
      const msg = await HttpUtil.post(`/panel/api/inbounds/groups/${id}/delete`, undefined, JSON_HEADERS);
      if (msg.success) {
        message.success(t('deleteSuccess'));
        fetchGroups();
      } else {
        message.error(msg.msg || t('somethingWentWrong'));
      }
    } catch {
      message.error(t('somethingWentWrong'));
    }
  };

  const handleAddInbounds = async () => {
    if (!editing || selInbounds.length === 0) return;
    try {
      for (const inboundId of selInbounds) {
        await HttpUtil.post(`/panel/api/inbounds/groups/${editing.id}/inbounds/add`, { inboundId }, JSON_HEADERS);
      }
      message.success(t('updateSuccess'));
      setSelInbounds([]);
      openInbounds(editing);
    } catch {
      message.error(t('somethingWentWrong'));
    }
  };

  const handleRemoveInbound = async (inboundId: number) => {
    if (!editing) return;
    try {
      await HttpUtil.post(`/panel/api/inbounds/groups/${editing.id}/inbounds/remove`, { inboundId }, JSON_HEADERS);
      message.success(t('updateSuccess'));
      openInbounds(editing);
    } catch {
      message.error(t('somethingWentWrong'));
    }
  };

  const handleLinkClients = async () => {
    if (!editing || selClients.length === 0) return;
    try {
      for (const clientId of selClients) {
        await HttpUtil.post(`/panel/api/inbounds/groups/${editing.id}/clients/link`, { clientId }, JSON_HEADERS);
      }
      message.success(t('updateSuccess'));
      setSelClients([]);
      openClients(editing);
    } catch {
      message.error(t('somethingWentWrong'));
    }
  };

  const handleUnlinkClient = async (clientId: number) => {
    if (!editing) return;
    try {
      await HttpUtil.post(`/panel/api/inbounds/groups/${editing.id}/clients/unlink`, { clientId }, JSON_HEADERS);
      message.success(t('updateSuccess'));
      openClients(editing);
    } catch {
      message.error(t('somethingWentWrong'));
    }
  };

  const columns = [
    { title: t('name'), dataIndex: 'name', key: 'name' },
    { title: t('desc'), dataIndex: 'description', key: 'description' },
    {
      title: t('inbounds'),
      dataIndex: 'inboundCount',
      key: 'inboundCount',
      render: (count: number) => <Tag color="blue">{count}</Tag>,
    },
    {
      title: t('createdAt'),
      dataIndex: 'createdAt',
      key: 'createdAt',
      render: (ts: number) => new Date(ts).toLocaleString(),
    },
    {
      title: t('operate'),
      key: 'operate',
      render: (_: unknown, record: InboundGroup) => (
        <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap' }}>
          {/* A reseller may read its own groups but never change their shape:
              renaming a group or emptying it would alter what the panel
              administrator granted, and the group may be shared. */}
          {!isReseller && (
            <Button type="link" size="small" onClick={() => openEdit(record)}>{t('edit')}</Button>
          )}
          <Button type="link" size="small" onClick={() => openInbounds(record)}>{t('inbounds')}</Button>
          <Button type="link" size="small" onClick={() => openClients(record)}>{t('clients')}</Button>
          {!isReseller && (
            <Button type="link" danger size="small" onClick={() => handleDelete(record.id)}>{t('delete')}</Button>
          )}
        </div>
      ),
    },
  ];

  const modalTitle = () => {
    switch (mode) {
      case 'create': return t('createInboundGroup');
      case 'edit': return t('editInboundGroup');
      case 'inbounds': return `${t('manageInbounds')}: ${editing?.name}`;
      case 'clients': return `${t('manageClients')}: ${editing?.name}`;
      default: return '';
    }
  };

  return (
    <Layout className="groups-page">
      <AppSidebar />
      <Layout className="content-shell">
        <Layout.Content id="content-layout" className="content-area">
          <Card>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 16 }}>
              <h2 style={{ margin: 0 }}>{isReseller ? t('myInboundGroups') : t('inboundGroups')}</h2>
              {!isReseller && (
                <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>
                  {t('createInboundGroup')}
                </Button>
              )}
            </div>
            <Table
              columns={columns}
              dataSource={groups}
              rowKey="id"
              loading={loading}
              pagination={{ pageSize: 20 }}
            />
          </Card>
        </Layout.Content>
      </Layout>

      {/* Create / Edit Modal */}
      <Modal
        title={modalTitle()}
        open={mode === 'create' || mode === 'edit'}
        onCancel={closeModal}
        onOk={handleSave}
        okText={mode === 'create' ? t('create') : t('save')}
        cancelText={t('cancel')}
        destroyOnClose
      >
        <Form layout="vertical" style={{ marginTop: 16 }}>
          <Form.Item label={t('name')} required>
            <Input
              value={formName}
              onChange={(e) => setFormName(e.target.value)}
              placeholder={t('name')}
              maxLength={64}
            />
          </Form.Item>
          <Form.Item label={t('desc')}>
            <Input.TextArea
              value={formDesc}
              onChange={(e) => setFormDesc(e.target.value)}
              rows={3}
              placeholder={t('desc')}
            />
          </Form.Item>
        </Form>
      </Modal>

      {/* Manage Inbounds Modal */}
      <Modal
        title={modalTitle()}
        open={mode === 'inbounds'}
        onCancel={closeModal}
        footer={null}
        width={700}
      >
        <div style={{ marginBottom: 16 }}>
          <h4>{t('currentInbounds')}</h4>
          <Table
            dataSource={groupInbounds}
            rowKey="id"
            size="small"
            columns={[
              { title: t('remark'), dataIndex: 'remark', key: 'remark' },
              { title: t('tag'), dataIndex: 'tag', key: 'tag' },
              { title: t('port'), dataIndex: 'port', key: 'port' },
              ...(isReseller
                ? []
                : [
                    {
                      title: t('operate'),
                      key: 'op',
                      render: (_: unknown, r: Inbound) => (
                        <Button type="link" danger size="small" onClick={() => handleRemoveInbound(r.id)}>
                          {t('remove')}
                        </Button>
                      ),
                    },
                  ]),
            ]}
          />
        </div>
        {!isReseller && (
          <div>
            <h4>{t('addInbounds')}</h4>
            <Select
              mode="multiple"
              style={{ width: '100%', marginBottom: 8 }}
              placeholder={t('selectInboundsToAdd')}
              options={availInbounds.map((i) => ({ value: i.id, label: `${i.remark} (${i.tag}:${i.port})` }))}
              value={selInbounds}
              onChange={setSelInbounds}
            />
            <Button type="primary" onClick={handleAddInbounds} disabled={selInbounds.length === 0}>
              {t('add')}
            </Button>
          </div>
        )}
      </Modal>

      {/* Manage Clients Modal */}
      <Modal
        title={modalTitle()}
        open={mode === 'clients'}
        onCancel={closeModal}
        footer={null}
        width={700}
      >
        <div style={{ marginBottom: 16 }}>
          <h4>{t('linkedClients')}</h4>
          <Table
            dataSource={groupClients}
            rowKey="id"
            size="small"
            columns={[
              { title: t('email'), dataIndex: 'email', key: 'email' },
              {
                title: t('enable'),
                dataIndex: 'enable',
                key: 'enable',
                render: (v: boolean) =>
                  v ? <Tag color="success">{t('enable')}</Tag> : <Tag color="error">{t('disable')}</Tag>,
              },
              ...(isReseller
                ? []
                : [
                    {
                      title: t('operate'),
                      key: 'op',
                      render: (_: unknown, r: Client) => (
                        <Button type="link" danger size="small" onClick={() => handleUnlinkClient(r.id)}>
                          {t('unlink')}
                        </Button>
                      ),
                    },
                  ]),
            ]}
          />
        </div>
        {!isReseller && (
          <div>
            <h4>{t('linkClients')}</h4>
            <Select
              mode="multiple"
              style={{ width: '100%', marginBottom: 8 }}
              placeholder={t('selectClientsToLink')}
              options={availClients.map((c) => ({ value: c.id, label: c.email }))}
              value={selClients}
              onChange={setSelClients}
            />
            <Button type="primary" onClick={handleLinkClients} disabled={selClients.length === 0}>
              {t('link')}
            </Button>
          </div>
        )}
      </Modal>
    </Layout>
  );
}