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
  Switch,
  Table,
  Tag,
  message,
} from 'antd';
import { PlusOutlined } from '@ant-design/icons';
import { HttpUtil } from '@/utils';
import type { Msg } from '@/utils';
import AppSidebar from '@/layouts/AppSidebar';

interface InboundGroup {
  id: number;
  name: string;
  inbound_count: number;
}

interface Reseller {
  id: number;
  username: string;
  note: string;
  enable: boolean;
  createdAt: number;
  groupIds: number[];
}

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } } as const;

export default function ResellersPage() {
  const { t } = useTranslation();
  const [resellers, setResellers] = useState<Reseller[]>([]);
  const [groups, setGroups] = useState<InboundGroup[]>([]);
  const [loading, setLoading] = useState(false);
  const [modalOpen, setModalOpen] = useState(false);
  const [editing, setEditing] = useState<Reseller | null>(null);
  const [formUsername, setFormUsername] = useState('');
  const [formPassword, setFormPassword] = useState('');
  const [formNote, setFormNote] = useState('');
  const [formGroups, setFormGroups] = useState<number[]>([]);
  const [formEnable, setFormEnable] = useState(true);

  const fetchResellers = useCallback(async () => {
    setLoading(true);
    try {
      const msg = await HttpUtil.post<Reseller[]>('/panel/api/inbounds/resellers', { action: 'list' }, JSON_HEADERS);
      if (msg.success && msg.obj) setResellers(msg.obj);
      else if (!msg.success) message.error(msg.msg || t('somethingWentWrong'));
    } catch {
      message.error(t('somethingWentWrong'));
    } finally {
      setLoading(false);
    }
  }, [t]);

  const fetchGroups = useCallback(async () => {
    try {
      const msg = await HttpUtil.get<InboundGroup[]>('/panel/api/inbounds/groups');
      if (msg.success && msg.obj) setGroups(msg.obj);
    } catch {
      /* silent */
    }
  }, []);

  useEffect(() => {
    fetchResellers();
    fetchGroups();
  }, [fetchResellers, fetchGroups]);

  const openCreate = () => {
    setEditing(null);
    setFormUsername('');
    setFormPassword('');
    setFormNote('');
    setFormGroups([]);
    setFormEnable(true);
    setModalOpen(true);
  };

  const openEdit = (r: Reseller) => {
    setEditing(r);
    setFormUsername(r.username);
    setFormPassword('');
    setFormNote(r.note || '');
    setFormGroups(r.groupIds || []);
    setFormEnable(r.enable);
    setModalOpen(true);
  };

  const handleSave = async () => {
    const username = formUsername.trim();
    if (!username) {
      message.error(t('name'));
      return;
    }
    try {
      const payload: Record<string, unknown> = { username, note: formNote, groupIds: formGroups, enable: formEnable };
      if (formPassword.trim()) payload.password = formPassword.trim();
      const msg = editing
        ? await HttpUtil.post('/panel/api/inbounds/resellers', { action: 'update', id: editing.id, ...payload }, JSON_HEADERS)
        : await HttpUtil.post('/panel/api/inbounds/resellers', { action: 'create', ...payload }, JSON_HEADERS);
      if (msg.success) {
        message.success(t(editing ? 'updateSuccess' : 'createSuccess'));
        setModalOpen(false);
        fetchResellers();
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
      const msg = await HttpUtil.post('/panel/api/inbounds/resellers', { action: 'delete', id }, JSON_HEADERS);
      if (msg.success) {
        message.success(t('deleteSuccess'));
        fetchResellers();
      } else {
        message.error(msg.msg || t('somethingWentWrong'));
      }
    } catch {
      message.error(t('somethingWentWrong'));
    }
  };

  const columns = [
    { title: t('name'), dataIndex: 'username', key: 'username' },
    { title: t('desc'), dataIndex: 'note', key: 'note' },
    {
      title: t('groups'),
      key: 'groups',
      render: (_: unknown, r: Reseller) => (
        <>{r.groupIds.map((gid) => (
          <Tag key={gid} color="blue" style={{ marginBottom: 2 }}>{groups.find((g) => g.id === gid)?.name || gid}</Tag>
        ))}</>
      ),
    },
    {
      title: t('enable'),
      dataIndex: 'enable',
      key: 'enable',
      render: (v: boolean) => v ? <Tag color="success">{t('enable')}</Tag> : <Tag color="error">{t('disable')}</Tag>,
    },
    {
      title: t('createdAt'),
      dataIndex: 'createdAt',
      key: 'createdAt',
      render: (ts: number) => new Date(ts).toLocaleString(),
    },
    {
      title: t('operate'),
      key: 'op',
      render: (_: unknown, r: Reseller) => (
        <div style={{ display: 'flex', gap: 8 }}>
          <Button type="link" size="small" onClick={() => openEdit(r)}>{t('edit')}</Button>
          <Button type="link" danger size="small" onClick={() => handleDelete(r.id)}>{t('delete')}</Button>
        </div>
      ),
    },
  ];

  return (
    <Layout className="groups-page">
      <AppSidebar />
      <Layout className="content-shell">
        <Layout.Content id="content-layout" className="content-area">
          <Card>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 16 }}>
              <h2 style={{ margin: 0 }}>{t('resellers')}</h2>
              <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>{t('createReseller')}</Button>
            </div>
            <Table columns={columns} dataSource={resellers} rowKey="id" loading={loading} pagination={{ pageSize: 20 }} />
          </Card>
        </Layout.Content>
      </Layout>

      <Modal
        title={editing ? t('editReseller') : t('createReseller')}
        open={modalOpen}
        onCancel={() => setModalOpen(false)}
        onOk={handleSave}
        okText={editing ? t('save') : t('create')}
        cancelText={t('cancel')}
        destroyOnClose
      >
        <Form layout="vertical" style={{ marginTop: 16 }}>
          <Form.Item label={t('name')} required>
            <Input value={formUsername} onChange={(e) => setFormUsername(e.target.value)} maxLength={64} />
          </Form.Item>
          <Form.Item label={editing ? t('passwordKeep') : t('password')} required={!editing}>
            <Input.Password value={formPassword} onChange={(e) => setFormPassword(e.target.value)} placeholder={editing ? '••••••' : ''} />
          </Form.Item>
          <Form.Item label={t('desc')}>
            <Input value={formNote} onChange={(e) => setFormNote(e.target.value)} />
          </Form.Item>
          <Form.Item label={t('groups')}>
            <Select
              mode="multiple"
              value={formGroups}
              onChange={setFormGroups}
              placeholder={t('selectGroups')}
              options={groups.map((g) => ({ value: g.id, label: `${g.name} (${g.inbound_count})` }))}
            />
          </Form.Item>
          <Form.Item label={t('enable')}>
            <Switch checked={formEnable} onChange={setFormEnable} />
          </Form.Item>
        </Form>
      </Modal>
    </Layout>
  );
}