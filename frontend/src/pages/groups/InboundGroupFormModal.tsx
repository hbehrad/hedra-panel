import { useEffect, useId, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button, Form, Input, Modal, Select, Space, Table, Tag, Tooltip, message } from 'antd';
import type { TableColumnsType } from 'antd';
import { DeleteOutlined, EditOutlined, PlusOutlined } from '@ant-design/icons';

import { HttpUtil } from '@/utils';
import { formatInboundLabel } from '@/lib/inbounds/label';
import type { InboundOption } from '@/hooks/useClients';
import type { InboundGroup } from '@/schemas/inbound';

/** A member inbound of a group, as returned by /inbounds/groups/:id/inbounds. */
interface GroupInbound {
  id: number;
  tag?: string;
  remark?: string;
  protocol?: string;
}

interface InboundGroupFormModalProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  groups: InboundGroup[];
  onSaved: () => void;
}

interface ApiMsg<T = unknown> {
  success?: boolean;
  msg?: string;
  obj?: T;
}

const JSON_HEADERS = { headers: { 'Content-Type': 'application/json' } } as const;

/**
 * Inbound groups are the unit of permission: a reseller owns the groups the
 * admin assigned to it. The admin manages them here, inline in the Groups
 * page, so the groups stay an organizing mechanism instead of a separate
 * top-level destination.
 */
export default function InboundGroupFormModal({
  open,
  onOpenChange,
  groups,
  onSaved,
}: InboundGroupFormModalProps) {
  const { t } = useTranslation();
  const uid = useId();
  const [messageApi, messageContextHolder] = message.useMessage();

  // --- Create state ---
  const [creating, setCreating] = useState(false);
  const [newName, setNewName] = useState('');
  const [newDesc, setNewDesc] = useState('');

  // --- Edit state ---
  const [editing, setEditing] = useState<InboundGroup | null>(null);
  const [editName, setEditName] = useState('');
  const [editDesc, setEditDesc] = useState('');
  const [groupInbounds, setGroupInbounds] = useState<GroupInbound[]>([]);
  const [memberLoading, setMemberLoading] = useState(false);
  const [pendingInboundId, setPendingInboundId] = useState<number | null>(null);

  // --- All inbounds available on this panel ---
  const [allInbounds, setAllInbounds] = useState<InboundOption[]>([]);

  useEffect(() => {
    if (!open) return;
    HttpUtil.get<InboundOption[]>('/panel/api/inbounds/options', undefined, {
      silent: true,
    })
      .then((msg) => {
        if (msg?.success && Array.isArray(msg.obj)) setAllInbounds(msg.obj);
      })
      .catch(() => {
        /* the picker stays empty; the admin can still create and rename groups */
      });
  }, [open]);

  // Reset the modal whenever it closes so a stale edit target never leaks.
  // Done in the close handlers (not an effect) so no state update lands in an
  // effect and triggers a cascading render.
  function resetState() {
    setCreating(false);
    setEditing(null);
    setNewName('');
    setNewDesc('');
    setEditName('');
    setEditDesc('');
    setGroupInbounds([]);
    setPendingInboundId(null);
  }

  async function fetchGroupInbounds(groupId: number) {
    setMemberLoading(true);
    try {
      const msg = (await HttpUtil.get<GroupInbound[]>(
        `/panel/api/inbounds/groups/${groupId}/inbounds`,
        undefined,
        { silent: true },
      )) as ApiMsg<GroupInbound[]>;
      setGroupInbounds(msg?.success && Array.isArray(msg.obj) ? msg.obj : []);
    } catch {
      setGroupInbounds([]);
    } finally {
      setMemberLoading(false);
    }
  }

  function openCreate() {
    setEditing(null);
    setNewName('');
    setNewDesc('');
    setCreating(true);
  }

  async function confirmCreate() {
    const name = newName.trim();
    if (!name) return;
    const msg = (await HttpUtil.post(
      '/panel/api/inbounds/groups',
      { name, description: newDesc.trim() },
      JSON_HEADERS,
    )) as ApiMsg<InboundGroup>;
    if (msg?.success) {
      messageApi.success(t('pages.inbounds.toasts.inboundUpdateSuccess'));
      setCreating(false);
      setNewName('');
      setNewDesc('');
      onSaved();
    } else {
      messageApi.error(msg?.msg || t('somethingWentWrong'));
    }
  }

  function openEdit(group: InboundGroup) {
    setCreating(false);
    setEditing(group);
    setEditName(group.name);
    setEditDesc(group.description || '');
    void fetchGroupInbounds(group.id);
  }

  async function confirmEdit() {
    if (!editing) return;
    const name = editName.trim();
    if (!name) return;
    const msg = (await HttpUtil.post(
      `/panel/api/inbounds/groups/${editing.id}`,
      { name, description: editDesc.trim() },
      JSON_HEADERS,
    )) as ApiMsg<InboundGroup>;
    if (msg?.success) {
      messageApi.success(t('pages.inbounds.toasts.inboundUpdateSuccess'));
      setEditing(null);
      onSaved();
    } else {
      messageApi.error(msg?.msg || t('somethingWentWrong'));
    }
  }

  function onDelete(group: InboundGroup) {
    Modal.confirm({
      title: t('pages.groups.deleteGroupOnly'),
      content: group.name,
      okText: t('delete'),
      okType: 'danger',
      cancelText: t('cancel'),
      onOk: async () => {
        const msg = (await HttpUtil.post(
          `/panel/api/inbounds/groups/${group.id}/delete`,
          {},
          JSON_HEADERS,
        )) as ApiMsg;
        if (msg?.success) {
          messageApi.success(t('pages.inbounds.toasts.inboundDeleteSuccess'));
          if (editing?.id === group.id) setEditing(null);
          onSaved();
        } else {
          messageApi.error(msg?.msg || t('somethingWentWrong'));
        }
      },
    });
  }

  async function addInbound(inboundId: number) {
    if (!editing) return;
    setPendingInboundId(inboundId);
    try {
      const msg = (await HttpUtil.post(
        `/panel/api/inbounds/groups/${editing.id}/inbounds/add`,
        { inboundId },
        JSON_HEADERS,
      )) as ApiMsg;
      if (msg?.success) {
        await fetchGroupInbounds(editing.id);
      } else {
        messageApi.error(msg?.msg || t('somethingWentWrong'));
      }
    } finally {
      setPendingInboundId(null);
    }
  }

  async function removeInbound(inboundId: number) {
    if (!editing) return;
    setPendingInboundId(inboundId);
    try {
      const msg = (await HttpUtil.post(
        `/panel/api/inbounds/groups/${editing.id}/inbounds/remove`,
        { inboundId },
        JSON_HEADERS,
      )) as ApiMsg;
      if (msg?.success) {
        await fetchGroupInbounds(editing.id);
      } else {
        messageApi.error(msg?.msg || t('somethingWentWrong'));
      }
    } finally {
      setPendingInboundId(null);
    }
  }

  /** Inbounds not yet in the group, so the picker never offers a duplicate. */
  const addableOptions = useMemo(() => {
    const memberIds = new Set(groupInbounds.map((ib) => ib.id));
    return allInbounds
      .filter((ib) => !memberIds.has(ib.id))
      .map((ib) => ({
        label: formatInboundLabel(ib.tag, ib.remark) || `#${ib.id}`,
        value: ib.id,
      }));
  }, [allInbounds, groupInbounds]);

  const memberColumns: TableColumnsType<GroupInbound> = [
    {
      title: t('pages.inbounds.tag'),
      dataIndex: 'tag',
      key: 'tag',
      render: (tag: string | undefined, row) => (
        <Tag style={{ margin: 0 }}>{tag || `#${row.id}`}</Tag>
      ),
    },
    {
      title: t('pages.inbounds.remark'),
      dataIndex: 'remark',
      key: 'remark',
      render: (remark: string | undefined) => remark || '-',
    },
    {
      title: t('pages.clients.actions'),
      key: 'actions',
      width: 70,
      render: (_v, row) => (
        <Tooltip title={t('remove')}>
          <Button
            size="small"
            type="text"
            danger
            loading={pendingInboundId === row.id}
            aria-label={`${t('remove')}: ${row.tag || row.id}`}
            icon={<DeleteOutlined aria-hidden />}
            onClick={() => void removeInbound(row.id)}
          />
        </Tooltip>
      ),
    },
  ];

  const groupColumns: TableColumnsType<InboundGroup> = [
    {
      title: t('pages.groups.name'),
      dataIndex: 'name',
      key: 'name',
      render: (name: string) => <Tag color="geekblue">{name}</Tag>,
    },
    {
      title: t('pages.groups.inboundCount'),
      dataIndex: 'inboundCount',
      key: 'inboundCount',
      width: 140,
      render: (count: number) => <span>{count || 0}</span>,
    },
    {
      title: t('pages.clients.actions'),
      key: 'actions',
      width: 90,
      render: (_v, row) => (
        <Space size={0}>
          <Tooltip title={t('pages.groups.editGroup')}>
            <Button
              size="small"
              type="text"
              aria-label={`${t('pages.groups.editGroup')}: ${row.name}`}
              icon={<EditOutlined aria-hidden />}
              onClick={() => openEdit(row)}
            />
          </Tooltip>
          <Tooltip title={t('delete')}>
            <Button
              size="small"
              type="text"
              danger
              aria-label={`${t('delete')}: ${row.name}`}
              icon={<DeleteOutlined aria-hidden />}
              onClick={() => onDelete(row)}
            />
          </Tooltip>
        </Space>
      ),
    },
  ];

  // --- Create view ---
  if (creating) {
    return (
      <>
        {messageContextHolder}
        <Modal
          open={open}
          title={t('pages.inbounds.inboundGroups')}
          okText={t('create')}
          cancelText={t('cancel')}
          onCancel={resetState}
          onOk={() => void confirmCreate()}
          destroyOnHidden
        >
          <Form layout="vertical">
            <Form.Item label={t('pages.groups.name')} htmlFor={`${uid}-create-name`}>
              <Input
                id={`${uid}-create-name`}
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                placeholder={t('pages.clients.groupPlaceholder')}
                autoFocus
              />
            </Form.Item>
            <Form.Item label={t('pages.groups.groupDescription')} htmlFor={`${uid}-create-desc`}>
              <Input
                id={`${uid}-create-desc`}
                value={newDesc}
                onChange={(e) => setNewDesc(e.target.value)}
                placeholder={t('pages.groups.optional')}
              />
            </Form.Item>
          </Form>
        </Modal>
      </>
    );
  }

  // --- Edit view ---
  if (editing) {
    return (
      <>
        {messageContextHolder}
        <Modal
          open={open}
          title={t('pages.groups.editGroupTitle', { name: editing.name })}
          width={720}
          footer={null}
          onCancel={resetState}
          destroyOnHidden
        >
          <Form layout="vertical">
            <Form.Item label={t('pages.groups.name')} htmlFor={`${uid}-edit-name`}>
              <Input
                id={`${uid}-edit-name`}
                value={editName}
                onChange={(e) => setEditName(e.target.value)}
                placeholder={t('pages.clients.groupPlaceholder')}
              />
            </Form.Item>
            <Form.Item label={t('pages.groups.groupDescription')} htmlFor={`${uid}-edit-desc`}>
              <Input
                id={`${uid}-edit-desc`}
                value={editDesc}
                onChange={(e) => setEditDesc(e.target.value)}
                placeholder={t('pages.groups.optional')}
              />
            </Form.Item>

            <Form.Item label={t('pages.groups.inboundMembers')} htmlFor={`${uid}-edit-add-inbound`}>
              <Space direction="vertical" size={8} style={{ width: '100%' }}>
                <Select
                  id={`${uid}-edit-add-inbound`}
                  value={null}
                  placeholder={t('pages.groups.addInboundsToGroup')}
                  options={addableOptions}
                  loading={pendingInboundId !== null}
                  showSearch
                  optionFilterProp="label"
                  style={{ width: '100%' }}
                  onChange={(value: number) => void addInbound(value)}
                />
                <Table<GroupInbound>
                  dataSource={groupInbounds}
                  columns={memberColumns}
                  rowKey="id"
                  size="small"
                  pagination={false}
                  loading={memberLoading}
                  locale={{ emptyText: t('noData') }}
                />
              </Space>
            </Form.Item>

            <Form.Item style={{ marginBottom: 0 }}>
              <Space>
                <Button type="primary" onClick={() => void confirmEdit()}>
                  {t('save')}
                </Button>
                <Button danger onClick={() => onDelete(editing)}>
                  {t('delete')}
                </Button>
              </Space>
            </Form.Item>
          </Form>
        </Modal>
      </>
    );
  }

  // --- List view ---
  return (
    <>
      {messageContextHolder}
      <Modal
        open={open}
        title={t('pages.inbounds.inboundGroups')}
        width={640}
        footer={null}
        onCancel={() => {
          resetState();
          onOpenChange(false);
        }}
        destroyOnHidden
      >
        <div style={{ marginBottom: 12 }}>
          <Button type="primary" icon={<PlusOutlined aria-hidden />} onClick={openCreate}>
            {t('create')}
          </Button>
        </div>

        <Table<InboundGroup>
          dataSource={groups}
          columns={groupColumns}
          rowKey="id"
          size="small"
          pagination={false}
          locale={{ emptyText: t('noData') }}
        />
      </Modal>
    </>
  );
}
