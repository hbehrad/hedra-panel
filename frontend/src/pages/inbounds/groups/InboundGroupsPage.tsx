import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Button,
  Card,
  Drawer,
  Form,
  Input,
  Modal,
  Select,
  Table,
  Tag,
  message,
} from 'antd';
import { PlusOutlined, EditOutlined, DeleteOutlined, SyncOutlined } from '@ant-design/icons';
import { FormField, rhfZodValidate } from '@/components/form/rhf';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { HttpUtil } from '@/utils';
import type { Msg } from '@/utils';

const InboundGroupSchema = z.object({
  name: z.string().min(1, { message: 'Name is required' }),
  description: z.string().optional(),
});

type InboundGroupForm = z.infer<typeof InboundGroupSchema>;

interface InboundGroup {
  id: number;
  name: string;
  description: string;
  inbound_count: number;
  inbounds?: Array<{ id: number; remark: string; tag: string; port: number }>;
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
  inbound_id?: number;
}

export default function InboundGroupsPage() {
  const { t } = useTranslation();
  const [groups, setGroups] = useState<InboundGroup[]>([]);
  const [inbounds, setInbounds] = useState<Inbound[]>([]);
  const [clients, setClients] = useState<Client[]>([]);
  const [loading, setLoading] = useState(false);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [drawerMode, setDrawerMode] = useState<'create' | 'edit' | 'inbounds' | 'clients'>('create');
  const [editingGroup, setEditingGroup] = useState<InboundGroup | null>(null);
  const [groupInbounds, setGroupInbounds] = useState<Inbound[]>([]);
  const [groupClients, setGroupClients] = useState<Client[]>([]);
  const [availableInbounds, setAvailableInbounds] = useState<Inbound[]>([]);
  const [availableClients, setAvailableClients] = useState<Client[]>([]);
  const [selectedInbounds, setSelectedInbounds] = useState<number[]>([]);
  const [selectedClients, setSelectedClients] = useState<number[]>([]);

  const form = useForm<InboundGroupForm>();

  const fetchGroups = async () => {
    setLoading(true);
    try {
      const msg: Msg<InboundGroup[]> = await HttpUtil.get('/panel/api/inbounds/groups');
      if (msg.success && msg.obj) setGroups(msg.obj);
      else message.error(msg.msg || t('somethingWentWrong'));
    } catch (e) {
      message.error(t('somethingWentWrong'));
    } finally {
      setLoading(false);
    }
  };

  const fetchInbounds = async () => {
    try {
      const msg: Msg<Inbound[]> = await HttpUtil.get('/panel/api/inbounds/list/slim');
      if (msg.success && msg.obj) setInbounds(msg.obj);
    } catch (e) {
      console.error(e);
    }
  };

  const fetchClients = async () => {
    try {
      const msg: Msg<Client[]> = await HttpUtil.get('/panel/api/clients/list');
      if (msg.success && msg.obj) setClients(msg.obj);
    } catch (e) {
      console.error(e);
    }
  };

  useEffect(() => {
    fetchGroups();
    fetchInbounds();
    fetchClients();
  }, []);

  const openCreateDrawer = () => {
    setDrawerMode('create');
    setEditingGroup(null);
    form.resetFields();
    setDrawerOpen(true);
  };

  const openEditDrawer = (group: InboundGroup) => {
    setDrawerMode('edit');
    setEditingGroup(group);
    form.setFieldsValue({ name: group.name, description: group.description || '' });
    setDrawerOpen(true);
  };

  const openInboundsDrawer = async (group: InboundGroup) => {
    setDrawerMode('inbounds');
    setEditingGroup(group);
    // Fetch group's current inbounds
    try {
      const msg: Msg<Inbound[]> = await HttpUtil.get(`/panel/api/inbounds/groups/${group.id}/inbounds`);
      if (msg.success && msg.obj) {
        setGroupInbounds(msg.obj);
        // Available inbounds = all - current
        const currentIds = new Set(msg.obj.map(i => i.id));
        setAvailableInbounds(inbounds.filter(i => !currentIds.has(i.id)));
        setSelectedInbounds([]);
      } else {
        message.error(msg.msg || t('somethingWentWrong'));
      }
    } catch (e) {
      message.error(t('somethingWentWrong'));
    }
    setDrawerOpen(true);
  };

  const openClientsDrawer = async (group: InboundGroup) => {
    setDrawerMode('clients');
    setEditingGroup(group);
    try {
      const msg: Msg<Client[]> = await HttpUtil.get(`/panel/api/inbounds/groups/${group.id}/clients`);
      if (msg.success && msg.obj) {
        setGroupClients(msg.obj);
        const currentIds = new Set(msg.obj.map(c => c.id));
        setAvailableClients(clients.filter(c => !currentIds.has(c.id) && c.enable));
        setSelectedClients([]);
      } else {
        message.error(msg.msg || t('somethingWentWrong'));
      }
    } catch (e) {
      message.error(t('somethingWentWrong'));
    }
    setDrawerOpen(true);
  };

  const handleSubmit = async (values: InboundGroupForm) => {
    try {
      const msg: Msg<InboundGroup> = drawerMode === 'create'
        ? await HttpUtil.post('/panel/api/inbounds/groups', values)
        : await HttpUtil.post(`/panel/api/inbounds/groups/${editingGroup!.id}`, values);
      if (msg.success) {
        message.success(t(drawerMode === 'create' ? 'createSuccess' : 'updateSuccess'));
        setDrawerOpen(false);
        fetchGroups();
      } else {
        message.error(msg.msg || t('somethingWentWrong'));
      }
    } catch (e) {
      message.error(t('somethingWentWrong'));
    }
  };

  const handleDelete = async (id: number) => {
    try {
      const msg = await HttpUtil.post(`/panel/api/inbounds/groups/${id}/delete`);
      if (msg.success) {
        message.success(t('deleteSuccess'));
        fetchGroups();
      } else {
        message.error(msg.msg || t('somethingWentWrong'));
      }
    } catch (e) {
      message.error(t('somethingWentWrong'));
    }
  };

  const handleAddInbounds = async () => {
    if (!editingGroup || selectedInbounds.length === 0) return;
    try {
      for (const inboundId of selectedInbounds) {
        const msg = await HttpUtil.post(`/panel/api/inbounds/groups/${editingGroup.id}/inbounds/add`, { inboundId });
        if (!msg.success) throw new Error(msg.msg);
      }
      message.success(t('updateSuccess'));
      setSelectedInbounds([]);
      openInboundsDrawer(editingGroup); // Refresh
    } catch (e) {
      message.error(t('somethingWentWrong'));
    }
  };

  const handleRemoveInbound = async (inboundId: number) => {
    if (!editingGroup) return;
    try {
      const msg = await HttpUtil.post(`/panel/api/inbounds/groups/${editingGroup.id}/inbounds/remove`, { inboundId });
      if (msg.success) {
        message.success(t('updateSuccess'));
        openInboundsDrawer(editingGroup); // Refresh
      } else {
        message.error(msg.msg || t('somethingWentWrong'));
      }
    } catch (e) {
      message.error(t('somethingWentWrong'));
    }
  };

  const handleLinkClients = async () => {
    if (!editingGroup || selectedClients.length === 0) return;
    try {
      for (const clientId of selectedClients) {
        const msg = await HttpUtil.post(`/panel/api/inbounds/groups/${editingGroup.id}/clients/link`, { clientId });
        if (!msg.success) throw new Error(msg.msg);
      }
      message.success(t('updateSuccess'));
      setSelectedClients([]);
      openClientsDrawer(editingGroup); // Refresh
    } catch (e) {
      message.error(t('somethingWentWrong'));
    }
  };

  const handleUnlinkClient = async (clientId: number) => {
    if (!editingGroup) return;
    try {
      const msg = await HttpUtil.post(`/panel/api/inbounds/groups/${editingGroup.id}/clients/unlink`, { clientId });
      if (msg.success) {
        message.success(t('updateSuccess'));
        openClientsDrawer(editingGroup); // Refresh
      } else {
        message.error(msg.msg || t('somethingWentWrong'));
      }
    } catch (e) {
      message.error(t('somethingWentWrong'));
    }
  };

  const columns = [
    {
      title: t('name'),
      dataIndex: 'name',
      key: 'name',
    },
    {
      title: t('description'),
      dataIndex: 'description',
      key: 'description',
    },
    {
      title: t('inbounds'),
      dataIndex: 'inbound_count',
      key: 'inbound_count',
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
      render: (_: any, record: InboundGroup) => (
        <div style={{ display: 'flex', gap: 8 }}>
          <Button type="link" icon={<EditOutlined />} onClick={() => openEditDrawer(record)}>{t('edit')}</Button>
          <Button type="link" icon={<SyncOutlined />} onClick={() => openInboundsDrawer(record)}>{t('inbounds')}</Button>
          <Button type="link" icon={<SyncOutlined />} onClick={() => openClientsDrawer(record)}>{t('clients')}</Button>
          <Button type="link" danger icon={<DeleteOutlined />} onClick={() => handleDelete(record.id)}>{t('delete')}</Button>
        </div>
      ),
    },
  ];

  const drawerContent = () => {
    switch (drawerMode) {
      case 'create':
      case 'edit':
        return (
          <Form form={form} layout="vertical" onFinish={handleSubmit}>
            <FormField name="name" label={t('name')} rules={{ required: true }}>
              <Input placeholder={t('name')} />
            </FormField>
            <FormField name="description" label={t('description')}>
              <Input.TextArea rows={3} placeholder={t('description')} />
            </FormField>
            <div style={{ textAlign: 'right', marginTop: 16 }}>
              <Button type="primary" htmlType="submit">
                {drawerMode === 'create' ? t('create') : t('save')}
              </Button>
            </div>
          </Form>
        );
      case 'inbounds':
        return (
          <div>
            <div style={{ marginBottom: 16 }}>
              <h4>{t('currentInbounds')}</h4>
              <Table
                dataSource={groupInbounds}
                rowKey="id"
                columns={[
                  { title: t('remark'), dataIndex: 'remark', key: 'remark' },
                  { title: t('tag'), dataIndex: 'tag', key: 'tag' },
                  { title: t('port'), dataIndex: 'port', key: 'port' },
                  {
                    title: t('operate'),
                    key: 'operate',
                    render: (_: any, record: Inbound) => (
                      <Button type="link" danger size="small" onClick={() => handleRemoveInbound(record.id)}>
                        {t('remove')}
                      </Button>
                    ),
                  },
                ]}
              />
            </div>
            <div>
              <h4>{t('addInbounds')}</h4>
              <Select
                mode="multiple"
                placeholder={t('selectInboundsToAdd')}
                options={availableInbounds.map(i => ({ value: i.id, label: `${i.remark} (${i.tag}:${i.port})` }))}
                value={selectedInbounds}
                onChange={setSelectedInbounds}
                style={{ width: '100%', marginBottom: 8 }}
              />
              <Button type="primary" onClick={handleAddInbounds} disabled={selectedInbounds.length === 0}>
                {t('add')}
              </Button>
            </div>
          </div>
        );
      case 'clients':
        return (
          <div>
            <div style={{ marginBottom: 16 }}>
              <h4>{t('linkedClients')}</h4>
              <Table
                dataSource={groupClients}
                rowKey="id"
                columns={[
                  { title: t('email'), dataIndex: 'email', key: 'email' },
                  { title: t('enable'), dataIndex: 'enable', key: 'enable', render: (v: boolean) => v ? <Tag color="success">{t('enable')}</Tag> : <Tag color="error">{t('disable')}</Tag> },
                  {
                    title: t('operate'),
                    key: 'operate',
                    render: (_: any, record: Client) => (
                      <Button type="link" danger size="small" onClick={() => handleUnlinkClient(record.id)}>
                        {t('unlink')}
                      </Button>
                    ),
                  },
                ]}
              />
            </div>
            <div>
              <h4>{t('linkClients')}</h4>
              <Select
                mode="multiple"
                placeholder={t('selectClientsToLink')}
                options={availableClients.map(c => ({ value: c.id, label: c.email }))}
                value={selectedClients}
                onChange={setSelectedClients}
                style={{ width: '100%', marginBottom: 8 }}
              />
              <Button type="primary" onClick={handleLinkClients} disabled={selectedClients.length === 0}>
                {t('link')}
              </Button>
            </div>
          </div>
        );
    }
  };

  const drawerTitle = {
    create: t('createInboundGroup'),
    edit: t('editInboundGroup'),
    inbounds: `${t('manageInbounds')}: ${editingGroup?.name}`,
    clients: `${t('manageClients')}: ${editingGroup?.name}`,
  }[drawerMode];

  return (
    <Card>
      <div style={{ display: 'flex', justifyContent: 'space-between', marginBottom: 16 }}>
        <h2>{t('inboundGroups')}</h2>
        <Button type="primary" icon={<PlusOutlined />} onClick={openCreateDrawer}>
          {t('createInboundGroup')}
        </Button>
      </div>
      <Table
        columns={columns}
        dataSource={groups}
        rowKey="id"
        loading={loading}
        pagination={{ pageSize: 20 }}
      />
      <Drawer
        title={drawerTitle}
        open={drawerOpen}
        onClose={() => setDrawerOpen(false)}
        width={drawerMode === 'inbounds' || drawerMode === 'clients' ? 700 : 500}
      >
        {drawerContent()}
      </Drawer>
    </Card>
  );
}