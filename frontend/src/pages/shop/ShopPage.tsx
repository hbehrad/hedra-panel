import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  AutoComplete,
  Button,
  Card,
  Col,
  Form,
  Input,
  InputNumber,
  Layout,
  Modal,
  Popconfirm,
  Row,
  Select,
  Space,
  Spin,
  Switch,
  Table,
  Tabs,
  Tag,
  Typography,
  message,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import {
  CheckOutlined,
  CloseOutlined,
  CreditCardOutlined,
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  ProfileOutlined,
  ReloadOutlined,
  ShopOutlined,
  ShoppingOutlined,
  TeamOutlined,
  WalletOutlined,
} from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import AppSidebar from '@/layouts/AppSidebar';
import { useMediaQuery } from '@/hooks/useMediaQuery';
import { HttpUtil } from '@/utils';
import type { InboundGroup } from '@/schemas/inbound';
import './ShopPage.css';

const BYTES_PER_GB = 1024 ** 3;
const JSON_OPTIONS = {
  headers: { 'Content-Type': 'application/json' },
  silent: true,
} as const;
const EMPTY_DASH = '—';

const QUERY_KEYS = {
  plans: (platform: ShopPlatform) => ['shop', 'plans', platform] as const,
  orders: (platform: ShopPlatform) => ['shop', 'orders', platform] as const,
  users: (platform: ShopPlatform) => ['shop', 'users', platform] as const,
  config: ['shop', 'config'] as const,
  groups: ['inbound-groups'] as const,
};

type ShopTab = 'plans' | 'orders' | 'users' | 'settings';
type ShopPlatform = 'all' | 'telegram' | 'bale';
type Timestamp = number | string | null | undefined;

interface ShopPlan {
  id: number;
  platform?: string;
  name: string;
  description: string;
  trafficBytes: number;
  durationDays: number;
  priceToman: number;
  groupId: number;
  clientGroup: string;
  limitIp: number;
  limitHwid: number;
  sortOrder: number;
  premiumEmoji: string;
  enable: boolean;
  isTrial: boolean;
  createdAt: Timestamp;
  updatedAt: Timestamp;
}

interface PlanPayload {
  id?: number;
  platform?: string;
  name: string;
  description: string;
  trafficBytes: number;
  durationDays: number;
  priceToman: number;
  groupId: number;
  clientGroup: string;
  limitIp: number;
  limitHwid: number;
  sortOrder: number;
  premiumEmoji: string;
  enable: boolean;
  isTrial: boolean;
}

interface PlanFormValues {
  platform?: string;
  name: string;
  description: string;
  trafficGB: number;
  durationDays: number;
  priceToman: number;
  groupId?: number;
  clientGroup: string;
  limitIp: number;
  limitHwid: number;
  sortOrder: number;
  premiumEmoji: string;
  enable: boolean;
  isTrial: boolean;
}

interface ShopOrder {
  id: number | string;
  platform?: string;
  telegramId?: number | string | null;
  buyerTelegramId?: number | string | null;
  username?: string | null;
  buyerUsername?: string | null;
  planName: string | null;
  clientEmail: string | null;
  kind?: string | null;
  type?: string | null;
  status: string | null;
  paymentMethod: string | null;
  receiptFileId?: string | null;
  smsReceiptId?: number | null;
  amountToman: number | string | null;
  discountPercent: number | string | null;
  createdAt: Timestamp;
  updatedAt: Timestamp;
  error: string | null;
}

interface ShopUser {
  id: number;
  platform?: string;
  telegramId: number;
  username: string | null;
  firstName: string | null;
  balanceToman: number | string | null;
  createdAt: Timestamp;
  updatedAt: Timestamp;
}

interface ShopConfig {
  shopName: string;
  cardNumber: string;
  cardHolder: string;
  currency: string;
  perGBPriceToman: number;
  minCustomGB: number;
  starUSD: number;
  starsEnabled: boolean;
  gramWallet: string;
  gramApiKey: string;
  baleWalletEnabled: boolean;
  baleWalletToken: string;
  smsEnabled: boolean;
  smsToken: string;
  smsAutoDeliver: boolean;
  smsAmountUnit: string;
  smsWindowHours: number;
  smsReminderEnabled: boolean;
  smsReminderMinutes: number;
}

interface BalanceFormValues {
  amountToman: number | null;
}

const DEFAULT_PLAN: PlanFormValues = {
  platform: 'telegram',
  name: '',
  description: '',
  trafficGB: 0,
  durationDays: 30,
  priceToman: 0,
  groupId: undefined,
  clientGroup: '',
  limitIp: 0,
  limitHwid: 0,
  sortOrder: 0,
  premiumEmoji: '',
  enable: true,
  isTrial: false,
};

const DEFAULT_CONFIG: ShopConfig = {
  shopName: 'HEDRA Shop',
  cardNumber: '',
  cardHolder: '',
  currency: '',
  perGBPriceToman: 5000,
  minCustomGB: 1,
  starUSD: 0.013,
  starsEnabled: true,
  gramWallet: '',
  gramApiKey: '',
  baleWalletEnabled: false,
  baleWalletToken: '',
  smsEnabled: false,
  smsToken: '',
  smsAutoDeliver: true,
  smsAmountUnit: 'rial',
  smsWindowHours: 24,
  smsReminderEnabled: true,
  smsReminderMinutes: 15,
};

const generateSmsToken = () => {
  const bytes = new Uint8Array(24);
  crypto.getRandomValues(bytes);
  return Array.from(bytes, (byte) => byte.toString(16).padStart(2, '0')).join('');
};

const PREMIUM_EMOJI_OPTIONS = [
  { value: '🔥', label: '🔥 Fire' },
  { value: '⭐', label: '⭐ Star' },
  { value: '💎', label: '💎 Diamond' },
  { value: '🚀', label: '🚀 Rocket' },
  { value: '👑', label: '👑 Crown' },
  { value: '⚡', label: '⚡ Lightning' },
  { value: '💰', label: '💰 Money bag' },
  { value: '🎁', label: '🎁 Gift' },
  { value: '🛡️', label: '🛡️ Shield' },
  { value: '❤️', label: '❤️ Heart' },
  { value: '🌟', label: '🌟 Glowing star' },
  { value: '✨', label: '✨ Sparkles' },
  { value: '🏆', label: '🏆 Trophy' },
  { value: '💳', label: '💳 Card' },
  { value: '📦', label: '📦 Package' },
  { value: '🛒', label: '🛒 Shopping cart' },
];

const STATUS_COLORS: Record<string, string> = {
  pending: 'processing',
  awaiting_payment: 'warning',
  awaiting_receipt: 'warning',
  awaiting_review: 'warning',
  pending_review: 'warning',
  processing: 'processing',
  delivering: 'processing',
  fulfilling: 'processing',
  paid: 'success',
  success: 'success',
  completed: 'success',
  failed: 'error',
  canceled: 'error',
  cancelled: 'error',
  expired: 'warning',
  refunded: 'purple',
  rejected: 'error',
};

const STATUS_TRANSLATIONS: Record<string, string> = {
  pending: 'pages.shop.orders.statusPending',
  awaiting_payment: 'pages.shop.orders.statusAwaitingPayment',
  awaiting_receipt: 'pages.shop.orders.statusAwaitingReceipt',
  awaiting_review: 'pages.shop.orders.statusAwaitingReview',
  pending_review: 'pages.shop.orders.statusAwaitingReview',
  processing: 'pages.shop.orders.statusProcessing',
  delivering: 'pages.shop.orders.statusDelivering',
  fulfilling: 'pages.shop.orders.statusDelivering',
  paid: 'pages.shop.orders.statusPaid',
  success: 'pages.shop.orders.statusSuccess',
  completed: 'pages.shop.orders.statusCompleted',
  failed: 'pages.shop.orders.statusFailed',
  canceled: 'pages.shop.orders.statusCancelled',
  cancelled: 'pages.shop.orders.statusCancelled',
  expired: 'pages.shop.orders.statusExpired',
  refunded: 'pages.shop.orders.statusRefunded',
  rejected: 'pages.shop.orders.statusRejected',
};

function finiteNumber(value: unknown): number | null {
  if (value === null || value === undefined || value === '') return null;
  const result = Number(value);
  return Number.isFinite(result) ? result : null;
}

function displayText(value: unknown): string {
  if (value === null || value === undefined) return EMPTY_DASH;
  const text = String(value).trim();
  return text || EMPTY_DASH;
}

function displayUsername(username: unknown): string {
  if (username === null || username === undefined) return EMPTY_DASH;
  const normalized = String(username).trim().replace(/^@+/, '');
  return normalized ? `@${normalized}` : EMPTY_DASH;
}

function formatDate(value: Timestamp, formatter: Intl.DateTimeFormat): string {
  const numeric = finiteNumber(value);
  if (numeric === null || numeric === 0) return EMPTY_DASH;
  const milliseconds = Math.abs(numeric) < 100_000_000_000 ? numeric * 1000 : numeric;
  const date = new Date(milliseconds);
  return Number.isNaN(date.getTime()) ? EMPTY_DASH : formatter.format(date);
}

function normalizedStatus(status: unknown): string {
  return typeof status === 'string'
    ? status
        .trim()
        .toLowerCase()
        .replace(/[\s-]+/g, '_')
    : '';
}

type OrderAction = 'approve' | 'reject' | 'delete';

const ORDER_ACTION_SUCCESS_KEYS: Record<OrderAction, string> = {
  approve: 'pages.shop.orders.approveSuccess',
  reject: 'pages.shop.orders.rejectSuccess',
  delete: 'pages.shop.orders.deleteSuccess',
};

const ORDER_ACTION_ERROR_KEYS: Record<OrderAction, string> = {
  approve: 'pages.shop.orders.approveError',
  reject: 'pages.shop.orders.rejectError',
  delete: 'pages.shop.orders.deleteError',
};

const ORDER_IN_FLIGHT_STATUSES = new Set(['processing', 'fulfilling', 'delivering']);

function canApproveOrder(order: ShopOrder): boolean {
  const status = normalizedStatus(order.status);
  const method = normalizedStatus(order.paymentMethod);
  const hasReceipt = Boolean((order.receiptFileId ?? '').trim());
  const hasSms = (finiteNumber(order.smsReceiptId) ?? 0) > 0;
  return status === 'pending_review' && method === 'card' && (hasReceipt || hasSms);
}

function canRejectOrder(order: ShopOrder): boolean {
  const status = normalizedStatus(order.status);
  return status === 'awaiting_receipt' || status === 'pending_review';
}

function canDeleteOrder(order: ShopOrder): boolean {
  return !ORDER_IN_FLIGHT_STATUSES.has(normalizedStatus(order.status));
}

function errorText(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback;
}

async function fetchList<T>(url: string, fallbackMessage: string): Promise<T[]> {
  const msg = await HttpUtil.get<T[]>(url, undefined, { silent: true });
  if (!msg.success) throw new Error(msg.msg || fallbackMessage);
  return Array.isArray(msg.obj) ? msg.obj : [];
}

function QueryErrorAlert({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  const { t } = useTranslation();
  if (!error) return null;
  return (
    <Alert
      type="error"
      showIcon
      style={{ marginBottom: 16 }}
      title={errorText(error, t('pages.shop.loadError'))}
      action={
        <Button size="small" onClick={onRetry}>
          {t('pages.shop.retry')}
        </Button>
      }
    />
  );
}

export default function ShopPage() {
  const { t, i18n } = useTranslation();
  const { isMobile } = useMediaQuery(991);
  const [messageApi, messageContextHolder] = message.useMessage();
  const queryClient = useQueryClient();
  const [activeTab, setActiveTab] = useState<ShopTab>('plans');
  const [platform, setPlatform] = useState<ShopPlatform>('all');
  const [planModalOpen, setPlanModalOpen] = useState(false);
  const [editingPlan, setEditingPlan] = useState<ShopPlan | null>(null);
  const [selectedUser, setSelectedUser] = useState<ShopUser | null>(null);
  const [planForm] = Form.useForm<PlanFormValues>();
  const [balanceForm] = Form.useForm<BalanceFormValues>();
  const [configForm] = Form.useForm<ShopConfig>();
  const smsBasePath = (window.X_UI_BASE_PATH || '/').replace(/\/+$/, '');
  const smsWebhookUrl = `${window.location.origin}${smsBasePath}/shop/sms`;
  const amountDelta = Form.useWatch('amountToman', balanceForm);

  const locale = i18n.resolvedLanguage || i18n.language || 'en-US';
  const moneyFormatter = useMemo(
    () => new Intl.NumberFormat(locale, { maximumFractionDigits: 0 }),
    [locale],
  );
  const decimalFormatter = useMemo(
    () => new Intl.NumberFormat(locale, { maximumFractionDigits: 3 }),
    [locale],
  );
  const dateFormatter = useMemo(
    () =>
      new Intl.DateTimeFormat(locale, {
        dateStyle: 'medium',
        timeStyle: 'short',
      }),
    [locale],
  );

  const money = (value: unknown) => {
    const numeric = finiteNumber(value);
    return numeric === null
      ? EMPTY_DASH
      : `${moneyFormatter.format(numeric)} ${t('pages.shop.toman')}`;
  };
  const traffic = (value: unknown) => {
    const numeric = finiteNumber(value);
    return numeric === null
      ? EMPTY_DASH
      : `${decimalFormatter.format(numeric / BYTES_PER_GB)} ${t('pages.shop.gb')}`;
  };
  const date = (value: Timestamp) => formatDate(value, dateFormatter);
  const requiredMessage = (field: string) => t('pages.shop.validation.required', { field });

  const platformParam = (value: ShopPlatform) =>
    value === 'all' ? '' : `?platform=${encodeURIComponent(value)}`;

  const plansQuery = useQuery({
    queryKey: QUERY_KEYS.plans(platform),
    queryFn: () =>
      fetchList<ShopPlan>(
        `/panel/api/shop/plans${platformParam(platform)}`,
        t('pages.shop.loadError'),
      ),
    enabled: activeTab === 'plans',
    staleTime: 10_000,
  });
  const ordersQuery = useQuery({
    queryKey: QUERY_KEYS.orders(platform),
    queryFn: () =>
      fetchList<ShopOrder>(
        `/panel/api/shop/orders${platformParam(platform)}`,
        t('pages.shop.loadError'),
      ),
    enabled: activeTab === 'orders',
    staleTime: 10_000,
  });
  const usersQuery = useQuery({
    queryKey: QUERY_KEYS.users(platform),
    queryFn: () =>
      fetchList<ShopUser>(
        `/panel/api/shop/users${platformParam(platform)}`,
        t('pages.shop.loadError'),
      ),
    enabled: activeTab === 'users',
    staleTime: 10_000,
  });
  const configQuery = useQuery({
    queryKey: QUERY_KEYS.config,
    queryFn: async () => {
      const msg = await HttpUtil.get<ShopConfig>('/panel/api/shop/config', undefined, {
        silent: true,
      });
      if (!msg.success) throw new Error(msg.msg || t('pages.shop.loadError'));
      return msg.obj ?? DEFAULT_CONFIG;
    },
    enabled: activeTab === 'settings',
    staleTime: 30_000,
  });
  const groupsQuery = useQuery({
    queryKey: QUERY_KEYS.groups,
    queryFn: () => fetchList<InboundGroup>('/panel/api/inbounds/groups', t('pages.shop.loadError')),
    enabled: activeTab === 'plans',
    staleTime: 30_000,
  });

  const plans = plansQuery.data ?? [];
  const orders = ordersQuery.data ?? [];
  const users = usersQuery.data ?? [];
  const groups = groupsQuery.data ?? [];

  useEffect(() => {
    if (planModalOpen) {
      planForm.setFieldsValue(
        editingPlan
          ? {
              platform: editingPlan.platform === 'bale' ? 'bale' : 'telegram',
              name: editingPlan.name ?? '',
              description: editingPlan.description ?? '',
              trafficGB: (finiteNumber(editingPlan.trafficBytes) ?? 0) / BYTES_PER_GB,
              durationDays: finiteNumber(editingPlan.durationDays) ?? 1,
              priceToman: finiteNumber(editingPlan.priceToman) ?? 0,
              groupId: editingPlan.groupId,
              clientGroup: editingPlan.clientGroup ?? '',
              limitIp: editingPlan.limitIp ?? 0,
              limitHwid: editingPlan.limitHwid ?? 0,
              sortOrder: editingPlan.sortOrder ?? 0,
              premiumEmoji: editingPlan.premiumEmoji ?? '',
              enable: Boolean(editingPlan.enable),
              isTrial: Boolean(editingPlan.isTrial),
            }
          : DEFAULT_PLAN,
      );
    }
  }, [editingPlan, planForm, planModalOpen]);

  useEffect(() => {
    if (selectedUser) balanceForm.setFieldsValue({ amountToman: null });
  }, [balanceForm, selectedUser]);

  useEffect(() => {
    if (configQuery.data) {
      configForm.setFieldsValue({
        shopName: configQuery.data.shopName ?? 'HEDRA Shop',
        cardNumber: configQuery.data.cardNumber ?? '',
        cardHolder: configQuery.data.cardHolder ?? '',
        currency: configQuery.data.currency ?? '',
        perGBPriceToman: configQuery.data.perGBPriceToman ?? 5000,
        minCustomGB: configQuery.data.minCustomGB ?? 1,
        starUSD: configQuery.data.starUSD ?? 0.013,
        starsEnabled: configQuery.data.starsEnabled ?? true,
        gramWallet: configQuery.data.gramWallet ?? '',
        gramApiKey: configQuery.data.gramApiKey ?? '',
        baleWalletEnabled: configQuery.data.baleWalletEnabled ?? false,
        baleWalletToken: configQuery.data.baleWalletToken ?? '',
        smsEnabled: configQuery.data.smsEnabled ?? false,
        smsToken: configQuery.data.smsToken ?? '',
        smsAutoDeliver: configQuery.data.smsAutoDeliver ?? true,
        smsAmountUnit: configQuery.data.smsAmountUnit ?? 'rial',
        smsWindowHours: configQuery.data.smsWindowHours ?? 24,
        smsReminderEnabled: configQuery.data.smsReminderEnabled ?? true,
        smsReminderMinutes: configQuery.data.smsReminderMinutes ?? 15,
      });
    }
  }, [configForm, configQuery.data]);

  const invalidatePlans = () => {
    void queryClient.invalidateQueries({ queryKey: ['shop', 'plans'] });
  };

  const savePlanMutation = useMutation({
    mutationFn: (payload: PlanPayload) =>
      HttpUtil.post('/panel/api/shop/plans', payload, JSON_OPTIONS),
    onSuccess: (msg, payload) => {
      if (!msg.success) {
        messageApi.error(msg.msg || t('pages.shop.plans.saveError'));
        return;
      }
      messageApi.success(
        t(payload.id === undefined ? 'pages.shop.plans.created' : 'pages.shop.plans.updated'),
      );
      setPlanModalOpen(false);
      setEditingPlan(null);
      invalidatePlans();
    },
    onError: (error) => messageApi.error(errorText(error, t('pages.shop.plans.saveError'))),
  });

  const deletePlanMutation = useMutation({
    mutationFn: (id: number) =>
      HttpUtil.post(`/panel/api/shop/plans/delete/${id}`, undefined, JSON_OPTIONS),
    onSuccess: (msg) => {
      if (!msg.success) {
        messageApi.error(msg.msg || t('pages.shop.plans.deleteError'));
        return;
      }
      messageApi.success(t('pages.shop.plans.deleted'));
      invalidatePlans();
    },
    onError: (error) => messageApi.error(errorText(error, t('pages.shop.plans.deleteError'))),
  });

  const balanceMutation = useMutation({
    mutationFn: (payload: { platform?: string; telegramId: number; amountToman: number }) =>
      HttpUtil.post('/panel/api/shop/users/balance', payload, JSON_OPTIONS),
    onSuccess: (msg) => {
      if (!msg.success) {
        messageApi.error(msg.msg || t('pages.shop.users.adjustError'));
        return;
      }
      messageApi.success(t('pages.shop.users.adjustSuccess'));
      setSelectedUser(null);
      void queryClient.invalidateQueries({ queryKey: ['shop', 'users'] });
    },
    onError: (error) => messageApi.error(errorText(error, t('pages.shop.users.adjustError'))),
  });

  const configMutation = useMutation({
    mutationFn: (payload: ShopConfig) =>
      HttpUtil.post('/panel/api/shop/config', payload, JSON_OPTIONS),
    onSuccess: (msg) => {
      if (!msg.success) {
        messageApi.error(msg.msg || t('pages.shop.settings.saveError'));
        return;
      }
      messageApi.success(t('pages.shop.settings.saveSuccess'));
      void queryClient.invalidateQueries({ queryKey: QUERY_KEYS.config });
    },
    onError: (error) => messageApi.error(errorText(error, t('pages.shop.settings.saveError'))),
  });

  const orderActionMutation = useMutation({
    mutationFn: ({ id, action }: { id: number; action: OrderAction }) =>
      HttpUtil.post(`/panel/api/shop/orders/${id}/${action}`, undefined, JSON_OPTIONS),
    onSuccess: (msg, { action }) => {
      if (!msg.success) {
        messageApi.error(msg.msg || t(ORDER_ACTION_ERROR_KEYS[action]));
        return;
      }
      messageApi.success(t(ORDER_ACTION_SUCCESS_KEYS[action]));
    },
    onError: (error, { action }) =>
      messageApi.error(errorText(error, t(ORDER_ACTION_ERROR_KEYS[action]))),
    onSettled: () => {
      void queryClient.invalidateQueries({ queryKey: ['shop', 'orders'] });
    },
  });

  const openCreatePlan = () => {
    setEditingPlan(null);
    setPlanModalOpen(true);
  };
  const openEditPlan = (plan: ShopPlan) => {
    setEditingPlan(plan);
    setPlanModalOpen(true);
  };
  const submitPlan = (values: PlanFormValues) => {
    if (values.groupId === undefined) return;
    const payload: PlanPayload = {
      ...(editingPlan ? { id: editingPlan.id } : {}),
      platform: values.platform === 'bale' ? 'bale' : 'telegram',
      name: values.name.trim(),
      description: values.description.trim(),
      trafficBytes: Math.round(values.trafficGB * BYTES_PER_GB),
      durationDays: Math.trunc(values.durationDays),
      priceToman: values.isTrial ? 0 : Math.trunc(values.priceToman),
      groupId: values.groupId,
      clientGroup: values.clientGroup.trim(),
      limitIp: Math.trunc(values.limitIp),
      limitHwid: Math.trunc(values.limitHwid),
      sortOrder: Math.trunc(values.sortOrder),
      premiumEmoji: values.premiumEmoji.trim(),
      enable: values.enable,
      isTrial: values.isTrial,
    };
    savePlanMutation.mutate(payload);
  };
  const togglePlan = (plan: ShopPlan, enable: boolean) => {
    savePlanMutation.mutate({
      id: plan.id,
      platform: plan.platform === 'bale' ? 'bale' : 'telegram',
      name: plan.name ?? '',
      description: plan.description ?? '',
      trafficBytes: finiteNumber(plan.trafficBytes) ?? 0,
      durationDays: finiteNumber(plan.durationDays) ?? 0,
      priceToman: finiteNumber(plan.priceToman) ?? 0,
      groupId: plan.groupId,
      clientGroup: plan.clientGroup ?? '',
      limitIp: plan.limitIp ?? 0,
      limitHwid: plan.limitHwid ?? 0,
      sortOrder: plan.sortOrder ?? 0,
      premiumEmoji: plan.premiumEmoji ?? '',
      enable,
      isTrial: Boolean(plan.isTrial),
    });
  };
  const submitBalance = (values: BalanceFormValues) => {
    if (!selectedUser || values.amountToman === null || values.amountToman === 0) return;
    balanceMutation.mutate({
      platform: selectedUser.platform === 'bale' ? 'bale' : 'telegram',
      telegramId: selectedUser.telegramId,
      amountToman: Math.trunc(values.amountToman),
    });
  };

  const durationText = (value: unknown) => {
    const numeric = finiteNumber(value);
    return numeric === null
      ? EMPTY_DASH
      : t('pages.shop.daysValue', { value: decimalFormatter.format(numeric) });
  };

  const renderPlanSwitch = (plan: ShopPlan) => (
    <Switch
      checked={Boolean(plan.enable)}
      loading={savePlanMutation.isPending && savePlanMutation.variables?.id === plan.id}
      disabled={savePlanMutation.isPending}
      aria-label={t(plan.enable ? 'pages.shop.enabled' : 'pages.shop.disabled')}
      onChange={(checked) => togglePlan(plan, checked)}
    />
  );

  const renderPlanActions = (plan: ShopPlan) => (
    <Space size={0}>
      <Button
        type="link"
        size="small"
        icon={<EditOutlined aria-hidden />}
        aria-label={t('pages.shop.edit')}
        onClick={() => openEditPlan(plan)}
      />
      <Popconfirm
        title={t('pages.shop.plans.deleteConfirmTitle')}
        description={t('pages.shop.plans.deleteConfirmDescription', { name: plan.name })}
        okText={t('pages.shop.delete')}
        cancelText={t('pages.shop.cancel')}
        okButtonProps={{ danger: true }}
        onConfirm={() => deletePlanMutation.mutate(plan.id)}
      >
        <Button
          type="link"
          size="small"
          danger
          icon={<DeleteOutlined aria-hidden />}
          aria-label={t('pages.shop.delete')}
          loading={deletePlanMutation.isPending && deletePlanMutation.variables === plan.id}
        />
      </Popconfirm>
    </Space>
  );

  const renderKindTag = (order: ShopOrder) => {
    const value = order.type ?? order.kind;
    const kind = typeof value === 'string' ? value.trim().toLowerCase() : '';
    if (kind === 'purchase') return <Tag color="blue">{t('pages.shop.orders.purchase')}</Tag>;
    if (kind === 'renew') return <Tag color="cyan">{t('pages.shop.orders.renew')}</Tag>;
    if (kind === 'trial') return <Tag color="green">{t('pages.shop.orders.trial')}</Tag>;
    if (kind === 'topup') return <Tag color="gold">{t('pages.shop.orders.topup')}</Tag>;
    return displayText(value);
  };

  const renderPaymentTag = (value: unknown) => {
    const method = typeof value === 'string' ? value.trim().toLowerCase() : '';
    if (method === 'wallet') return <Tag color="gold">{t('pages.shop.orders.wallet')}</Tag>;
    if (method === 'card') return <Tag color="geekblue">{t('pages.shop.orders.card')}</Tag>;
    if (method === 'stars') return <Tag color="purple">{t('pages.shop.orders.stars')}</Tag>;
    if (method === 'gram') return <Tag color="cyan">{t('pages.shop.orders.gram')}</Tag>;
    return displayText(value);
  };

  const renderStatusTag = (value: unknown) => {
    const status = normalizedStatus(value);
    if (!status) return <Tag>{t('pages.shop.orders.statusUnknown')}</Tag>;
    const translationKey = STATUS_TRANSLATIONS[status];
    return (
      <Tag color={STATUS_COLORS[status] ?? 'default'}>
        {translationKey ? t(translationKey) : displayText(value)}
      </Tag>
    );
  };

  const renderOrderActions = (order: ShopOrder) => {
    const numericId = finiteNumber(order.id);
    if (numericId === null || numericId <= 0) return EMPTY_DASH;
    const id = Math.trunc(numericId);
    const busy = orderActionMutation.isPending;
    const currentAction =
      busy && orderActionMutation.variables?.id === id
        ? orderActionMutation.variables.action
        : null;
    const approve = canApproveOrder(order);
    const reject = canRejectOrder(order);
    const remove = canDeleteOrder(order);
    return (
      <Space size={0}>
        {approve && (
          <Popconfirm
            title={t('pages.shop.orders.approveConfirmTitle', { id })}
            description={t('pages.shop.orders.approveConfirmDescription')}
            okText={t('pages.shop.orders.approve')}
            cancelText={t('pages.shop.cancel')}
            onConfirm={() => orderActionMutation.mutate({ id, action: 'approve' })}
            disabled={busy}
          >
            <Button
              type="link"
              size="small"
              icon={<CheckOutlined aria-hidden />}
              title={t('pages.shop.orders.approve')}
              aria-label={t('pages.shop.orders.approve')}
              loading={currentAction === 'approve'}
              disabled={busy}
            />
          </Popconfirm>
        )}
        {reject && (
          <Popconfirm
            title={t('pages.shop.orders.rejectConfirmTitle', { id })}
            description={t('pages.shop.orders.rejectConfirmDescription')}
            okText={t('pages.shop.orders.reject')}
            cancelText={t('pages.shop.cancel')}
            okButtonProps={{ danger: true }}
            onConfirm={() => orderActionMutation.mutate({ id, action: 'reject' })}
            disabled={busy}
          >
            <Button
              type="link"
              size="small"
              danger
              icon={<CloseOutlined aria-hidden />}
              title={t('pages.shop.orders.reject')}
              aria-label={t('pages.shop.orders.reject')}
              loading={currentAction === 'reject'}
              disabled={busy}
            />
          </Popconfirm>
        )}
        {remove ? (
          <Popconfirm
            title={t('pages.shop.orders.deleteConfirmTitle', { id })}
            description={t('pages.shop.orders.deleteConfirmDescription')}
            okText={t('pages.shop.delete')}
            cancelText={t('pages.shop.cancel')}
            okButtonProps={{ danger: true }}
            onConfirm={() => orderActionMutation.mutate({ id, action: 'delete' })}
            disabled={busy}
          >
            <Button
              type="link"
              size="small"
              danger
              icon={<DeleteOutlined aria-hidden />}
              title={t('pages.shop.delete')}
              aria-label={t('pages.shop.delete')}
              loading={currentAction === 'delete'}
              disabled={busy}
            />
          </Popconfirm>
        ) : (
          <Button
            type="link"
            size="small"
            danger
            icon={<DeleteOutlined aria-hidden />}
            title={t('pages.shop.orders.deleteInFlight')}
            aria-label={t('pages.shop.orders.deleteInFlight')}
            disabled
          />
        )}
      </Space>
    );
  };

  const renderUserActions = (user: ShopUser) => (
    <Button
      size="small"
      icon={<WalletOutlined aria-hidden />}
      onClick={() => setSelectedUser(user)}
    >
      {t('pages.shop.users.adjustBalance')}
    </Button>
  );

  const renderPlatformTag = (value: unknown) => {
    const platform = typeof value === 'string' ? value.trim().toLowerCase() : 'telegram';
    if (platform === 'bale') return <Tag color="orange">{t('pages.shop.platformBale')}</Tag>;
    return <Tag color="geekblue">{t('pages.shop.platformTelegram')}</Tag>;
  };

  const planColumns: ColumnsType<ShopPlan> = [
    {
      title: t('pages.shop.plans.name'),
      dataIndex: 'name',
      key: 'name',
      width: 140,
      render: (value: unknown) => <Typography.Text strong>{displayText(value)}</Typography.Text>,
    },
    {
      title: t('pages.shop.platform'),
      dataIndex: 'platform',
      key: 'platform',
      width: 90,
      responsive: ['lg'],
      render: renderPlatformTag,
    },
    {
      title: t('pages.shop.plans.descriptionLabel'),
      dataIndex: 'description',
      key: 'description',
      width: 140,
      responsive: ['xxl'],
      ellipsis: true,
      render: displayText,
    },
    {
      title: t('pages.shop.plans.trafficGB'),
      dataIndex: 'trafficBytes',
      key: 'trafficBytes',
      width: 88,
      render: traffic,
    },
    {
      title: t('pages.shop.plans.durationDays'),
      dataIndex: 'durationDays',
      key: 'durationDays',
      width: 82,
      responsive: ['lg'],
      render: (value: unknown) => {
        const numeric = finiteNumber(value);
        return numeric === null
          ? EMPTY_DASH
          : t('pages.shop.daysValue', { value: decimalFormatter.format(numeric) });
      },
    },
    {
      title: t('pages.shop.plans.priceToman'),
      dataIndex: 'priceToman',
      key: 'priceToman',
      width: 110,
      render: money,
    },
    {
      title: t('pages.shop.plans.inboundGroup'),
      dataIndex: 'groupId',
      key: 'groupId',
      width: 110,
      responsive: ['xl'],
      render: (value: number) => (
        <Tag color="blue">{groups.find((group) => group.id === value)?.name ?? `#${value}`}</Tag>
      ),
    },
    {
      title: t('pages.shop.plans.clientGroup'),
      dataIndex: 'clientGroup',
      key: 'clientGroup',
      width: 96,
      responsive: ['xl'],
      render: (value: unknown) => {
        const text = displayText(value);
        return text === EMPTY_DASH ? text : <Tag color="purple">{text}</Tag>;
      },
    },
    {
      title: t('pages.shop.orders.kind'),
      key: 'isTrial',
      width: 72,
      responsive: ['xl'],
      render: (_, plan) =>
        plan.isTrial ? (
          <Tag color="green">{t('pages.shop.orders.trial')}</Tag>
        ) : (
          <Tag>{t('pages.shop.orders.purchase')}</Tag>
        ),
    },
    {
      title: t('pages.shop.plans.premiumEmoji'),
      dataIndex: 'premiumEmoji',
      key: 'premiumEmoji',
      width: 55,
      responsive: ['xxl'],
      render: displayText,
    },
    {
      title: t('pages.shop.plans.sortOrder'),
      dataIndex: 'sortOrder',
      key: 'sortOrder',
      width: 60,
      responsive: ['xxl'],
      sorter: (a, b) => a.sortOrder - b.sortOrder,
      defaultSortOrder: 'ascend',
    },
    {
      title: t('pages.shop.plans.limitIp'),
      dataIndex: 'limitIp',
      key: 'limitIp',
      width: 65,
      responsive: ['xxl'],
      render: (value: number) => (value > 0 ? value : t('pages.shop.plans.unlimited')),
    },
    {
      title: t('pages.shop.plans.limitHwid'),
      dataIndex: 'limitHwid',
      key: 'limitHwid',
      width: 70,
      responsive: ['xxl'],
      render: (value: number) => (value > 0 ? value : t('pages.shop.plans.unlimited')),
    },
    {
      title: t('pages.shop.enabled'),
      dataIndex: 'enable',
      key: 'enable',
      width: 68,
      render: (_, plan) => renderPlanSwitch(plan),
    },
    {
      title: t('pages.shop.dates'),
      key: 'dates',
      width: 135,
      responsive: ['xxl'],
      render: (_, plan) => (
        <Space direction="vertical" size={0}>
          <Typography.Text>{date(plan.createdAt)}</Typography.Text>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {t('pages.shop.updatedAt')}: {date(plan.updatedAt)}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: t('pages.shop.actions'),
      key: 'actions',
      width: 82,
      fixed: 'right',
      render: (_, plan) => renderPlanActions(plan),
    },
  ];

  const orderColumns: ColumnsType<ShopOrder> = [
    {
      title: t('pages.shop.orders.orderId'),
      dataIndex: 'id',
      key: 'id',
      width: 58,
      render: displayText,
    },
    {
      title: t('pages.shop.platform'),
      dataIndex: 'platform',
      key: 'platform',
      width: 90,
      responsive: ['lg'],
      render: renderPlatformTag,
    },
    {
      title: t('pages.shop.orders.buyer'),
      key: 'buyer',
      width: 128,
      render: (_, order) => (
        <Space direction="vertical" size={0}>
          <Typography.Text>
            {displayUsername(order.buyerUsername ?? order.username)}
          </Typography.Text>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {t('pages.shop.users.telegramId')}:{' '}
            {displayText(order.buyerTelegramId ?? order.telegramId)}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: t('pages.shop.orders.plan'),
      dataIndex: 'planName',
      key: 'planName',
      width: 96,
      responsive: ['lg'],
      render: displayText,
    },
    {
      title: t('pages.shop.orders.client'),
      dataIndex: 'clientEmail',
      key: 'clientEmail',
      width: 112,
      responsive: ['xl'],
      ellipsis: true,
      render: displayText,
    },
    {
      title: t('pages.shop.orders.kind'),
      key: 'kind',
      width: 68,
      responsive: ['xl'],
      render: (_, order) => renderKindTag(order),
    },
    {
      title: t('pages.shop.orders.amount'),
      key: 'amount',
      width: 105,
      render: (_, order) => {
        const discount = finiteNumber(order.discountPercent);
        return (
          <Space direction="vertical" size={0}>
            <Typography.Text strong>{money(order.amountToman)}</Typography.Text>
            <Typography.Text type="secondary" style={{ fontSize: 12 }}>
              {t('pages.shop.orders.discount')}:{' '}
              {discount === null ? EMPTY_DASH : `${decimalFormatter.format(discount)}%`}
            </Typography.Text>
          </Space>
        );
      },
    },
    {
      title: t('pages.shop.orders.paymentMethod'),
      dataIndex: 'paymentMethod',
      key: 'paymentMethod',
      width: 85,
      responsive: ['md'],
      render: renderPaymentTag,
    },
    {
      title: t('pages.shop.orders.status'),
      dataIndex: 'status',
      key: 'status',
      width: 100,
      render: renderStatusTag,
    },
    {
      title: t('pages.shop.dates'),
      key: 'dates',
      width: 150,
      responsive: ['xxl'],
      render: (_, order) => (
        <Space direction="vertical" size={0}>
          <Typography.Text>{date(order.createdAt)}</Typography.Text>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {t('pages.shop.updatedAt')}: {date(order.updatedAt)}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: t('pages.shop.orders.error'),
      dataIndex: 'error',
      key: 'error',
      width: 160,
      responsive: ['xxl'],
      render: (value: unknown) => {
        const text = displayText(value);
        return text === EMPTY_DASH ? (
          text
        ) : (
          <Typography.Text type="danger" style={{ overflowWrap: 'anywhere' }}>
            {text}
          </Typography.Text>
        );
      },
    },
    {
      title: t('pages.shop.actions'),
      key: 'actions',
      width: 100,
      fixed: 'right',
      render: (_, order) => renderOrderActions(order),
    },
  ];

  const userColumns: ColumnsType<ShopUser> = [
    {
      title: t('pages.shop.platform'),
      dataIndex: 'platform',
      key: 'platform',
      width: 90,
      responsive: ['lg'],
      render: renderPlatformTag,
    },
    {
      title: t('pages.shop.users.telegramId'),
      dataIndex: 'telegramId',
      key: 'telegramId',
      width: 135,
      render: (value: number) => (
        <Typography.Text copyable={{ text: String(value) }}>{displayText(value)}</Typography.Text>
      ),
    },
    {
      title: t('pages.shop.users.user'),
      key: 'user',
      width: 165,
      render: (_, user) => (
        <Space direction="vertical" size={0}>
          <Typography.Text strong>{displayText(user.firstName)}</Typography.Text>
          <Typography.Text type="secondary">{displayUsername(user.username)}</Typography.Text>
        </Space>
      ),
    },
    {
      title: t('pages.shop.users.wallet'),
      dataIndex: 'balanceToman',
      key: 'balanceToman',
      width: 120,
      render: (value: unknown) => {
        const numeric = finiteNumber(value);
        return (
          <Typography.Text strong type={numeric !== null && numeric < 0 ? 'danger' : undefined}>
            {money(value)}
          </Typography.Text>
        );
      },
    },
    {
      title: t('pages.shop.dates'),
      key: 'dates',
      width: 150,
      responsive: ['xl'],
      render: (_, user) => (
        <Space direction="vertical" size={0}>
          <Typography.Text>{date(user.createdAt)}</Typography.Text>
          <Typography.Text type="secondary" style={{ fontSize: 12 }}>
            {t('pages.shop.updatedAt')}: {date(user.updatedAt)}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: t('pages.shop.actions'),
      key: 'actions',
      width: 130,
      fixed: 'right',
      render: (_, user) => renderUserActions(user),
    },
  ];

  const refreshActiveTab = () => {
    if (activeTab === 'plans') {
      void plansQuery.refetch();
      void groupsQuery.refetch();
    } else if (activeTab === 'orders') void ordersQuery.refetch();
    else if (activeTab === 'users') void usersQuery.refetch();
    else void configQuery.refetch();
  };
  const activeLoading =
    activeTab === 'plans'
      ? plansQuery.isFetching || groupsQuery.isFetching
      : activeTab === 'orders'
        ? ordersQuery.isFetching
        : activeTab === 'users'
          ? usersQuery.isFetching
          : configQuery.isFetching;

  const currentBalance = finiteNumber(selectedUser?.balanceToman);
  const numericDelta = finiteNumber(amountDelta);
  const projectedBalance =
    currentBalance !== null && numericDelta !== null ? currentBalance + numericDelta : null;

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
                flexWrap: 'wrap',
                gap: 16,
                marginBottom: 12,
              }}
            >
              <Space size={12} align="start">
                <div
                  style={{
                    display: 'grid',
                    placeItems: 'center',
                    width: 44,
                    height: 44,
                    flexShrink: 0,
                    borderRadius: 12,
                    color: 'var(--ant-color-primary)',
                    background: 'var(--ant-color-primary-bg)',
                    fontSize: 22,
                  }}
                >
                  <ShopOutlined aria-hidden />
                </div>
                <div>
                  <Typography.Title
                    level={2}
                    style={{ margin: 0, fontSize: 'clamp(22px, 4vw, 28px)' }}
                  >
                    {t('menu.shop')}
                  </Typography.Title>
                  <Typography.Text type="secondary">{t('pages.shop.subtitle')}</Typography.Text>
                </div>
              </Space>
              <Space wrap>
                {activeTab !== 'settings' && (
                  <Select<ShopPlatform>
                    value={platform}
                    onChange={(value) => setPlatform(value)}
                    style={{ minWidth: 150 }}
                    aria-label={t('pages.shop.platformFilter')}
                    options={[
                      { value: 'all', label: t('pages.shop.platformAll') },
                      { value: 'telegram', label: t('pages.shop.platformTelegram') },
                      { value: 'bale', label: t('pages.shop.platformBale') },
                    ]}
                  />
                )}
                {activeTab === 'plans' && (
                  <Button
                    type="primary"
                    icon={<PlusOutlined aria-hidden />}
                    onClick={openCreatePlan}
                  >
                    {t('pages.shop.plans.add')}
                  </Button>
                )}
                <Button
                  icon={<ReloadOutlined aria-hidden />}
                  loading={activeLoading}
                  onClick={refreshActiveTab}
                >
                  {t('pages.shop.refresh')}
                </Button>
              </Space>
            </div>

            <Tabs
              activeKey={activeTab}
              onChange={(key) => setActiveTab(key as ShopTab)}
              items={[
                {
                  key: 'plans',
                  label: (
                    <Space size={6}>
                      <ShoppingOutlined aria-hidden />
                      {t('pages.shop.tabs.plans')}
                    </Space>
                  ),
                  children: (
                    <>
                      <QueryErrorAlert
                        error={plansQuery.error}
                        onRetry={() => void plansQuery.refetch()}
                      />
                      <QueryErrorAlert
                        error={groupsQuery.error}
                        onRetry={() => void groupsQuery.refetch()}
                      />
                      {isMobile ? (
                        <Spin aria-live="off" spinning={plansQuery.isFetching}>
                          <div className="shop-cards">
                            {plans.length === 0 ? (
                              <div className="shop-cards-empty">{t('pages.shop.plans.empty')}</div>
                            ) : (
                              plans.map((plan) => {
                                const group = groups.find((item) => item.id === plan.groupId);
                                return (
                                  <div className="shop-card" key={plan.id}>
                                    <div className="shop-card-head">
                                      <span className="shop-card-title">
                                        {displayText(plan.name)}
                                      </span>
                                      {renderPlanSwitch(plan)}
                                    </div>
                                    {plan.description && (
                                      <div className="shop-card-note">
                                        {displayText(plan.description)}
                                      </div>
                                    )}
                                    <div className="shop-card-meta">
                                      <span>
                                        {t('pages.shop.plans.trafficGB')}:{' '}
                                        {traffic(plan.trafficBytes)}
                                      </span>
                                      <span>
                                        {t('pages.shop.plans.durationDays')}:{' '}
                                        {durationText(plan.durationDays)}
                                      </span>
                                      <span>
                                        {t('pages.shop.plans.priceToman')}: {money(plan.priceToman)}
                                      </span>
                                    </div>
                                    {(group || plan.clientGroup) && (
                                      <div className="shop-card-tags">
                                        {group && <Tag color="blue">{group.name}</Tag>}
                                        {plan.clientGroup && (
                                          <Tag color="purple">{plan.clientGroup}</Tag>
                                        )}
                                      </div>
                                    )}
                                    <div className="shop-card-foot">
                                      <span className="shop-card-date">
                                        {t('pages.shop.dates')}: {date(plan.createdAt)}
                                      </span>
                                      {renderPlanActions(plan)}
                                    </div>
                                  </div>
                                );
                              })
                            )}
                          </div>
                        </Spin>
                      ) : (
                        <Table<ShopPlan>
                          rowKey="id"
                          columns={planColumns}
                          dataSource={plans}
                          loading={plansQuery.isFetching}
                          scroll={{ x: 'max-content' }}
                          pagination={{ pageSize: 10, showSizeChanger: true }}
                          locale={{ emptyText: t('pages.shop.plans.empty') }}
                        />
                      )}
                    </>
                  ),
                },
                {
                  key: 'orders',
                  label: (
                    <Space size={6}>
                      <ProfileOutlined aria-hidden />
                      {t('pages.shop.tabs.orders')}
                    </Space>
                  ),
                  children: (
                    <>
                      <QueryErrorAlert
                        error={ordersQuery.error}
                        onRetry={() => void ordersQuery.refetch()}
                      />
                      {isMobile ? (
                        <Spin aria-live="off" spinning={ordersQuery.isFetching}>
                          <div className="shop-cards">
                            {orders.length === 0 ? (
                              <div className="shop-cards-empty">{t('pages.shop.orders.empty')}</div>
                            ) : (
                              orders.map((order) => {
                                const discount = finiteNumber(order.discountPercent);
                                return (
                                  <div className="shop-card" key={String(order.id)}>
                                    <div className="shop-card-head">
                                      <span className="shop-card-title">
                                        {t('pages.shop.orders.orderId')}: {displayText(order.id)}
                                      </span>
                                      {renderStatusTag(order.status)}
                                    </div>
                                    <div className="shop-card-meta">
                                      <span>
                                        {t('pages.shop.orders.buyer')}:{' '}
                                        {displayUsername(order.buyerUsername ?? order.username)} (
                                        {displayText(order.buyerTelegramId ?? order.telegramId)})
                                      </span>
                                      <span>
                                        {t('pages.shop.orders.plan')}: {displayText(order.planName)}
                                      </span>
                                      {order.clientEmail && (
                                        <span>
                                          {t('pages.shop.orders.client')}:{' '}
                                          {displayText(order.clientEmail)}
                                        </span>
                                      )}
                                      <span>
                                        {t('pages.shop.orders.amount')}: {money(order.amountToman)}{' '}
                                        · {t('pages.shop.orders.discount')}:{' '}
                                        {discount === null
                                          ? EMPTY_DASH
                                          : `${decimalFormatter.format(discount)}%`}
                                      </span>
                                      <span>
                                        {t('pages.shop.orders.paymentMethod')}:{' '}
                                        {renderPaymentTag(order.paymentMethod)}
                                      </span>
                                      <span>
                                        {t('pages.shop.dates')}: {date(order.createdAt)}
                                      </span>
                                    </div>
                                    <div className="shop-card-tags">{renderKindTag(order)}</div>
                                    {order.error && (
                                      <div className="shop-card-note shop-card-error">
                                        {displayText(order.error)}
                                      </div>
                                    )}
                                    <div className="shop-card-foot">
                                      <span className="shop-card-date">
                                        {t('pages.shop.updatedAt')}: {date(order.updatedAt)}
                                      </span>
                                      {renderOrderActions(order)}
                                    </div>
                                  </div>
                                );
                              })
                            )}
                          </div>
                        </Spin>
                      ) : (
                        <Table<ShopOrder>
                          rowKey="id"
                          columns={orderColumns}
                          dataSource={orders}
                          loading={ordersQuery.isFetching}
                          scroll={{ x: 'max-content' }}
                          size="small"
                          pagination={{ pageSize: 15, showSizeChanger: true }}
                          locale={{ emptyText: t('pages.shop.orders.empty') }}
                        />
                      )}
                    </>
                  ),
                },
                {
                  key: 'users',
                  label: (
                    <Space size={6}>
                      <TeamOutlined aria-hidden />
                      {t('pages.shop.tabs.users')}
                    </Space>
                  ),
                  children: (
                    <>
                      <QueryErrorAlert
                        error={usersQuery.error}
                        onRetry={() => void usersQuery.refetch()}
                      />
                      {isMobile ? (
                        <Spin aria-live="off" spinning={usersQuery.isFetching}>
                          <div className="shop-cards">
                            {users.length === 0 ? (
                              <div className="shop-cards-empty">{t('pages.shop.users.empty')}</div>
                            ) : (
                              users.map((user) => (
                                <div className="shop-card" key={user.id}>
                                  <div className="shop-card-head">
                                    <span className="shop-card-title">
                                      {displayText(user.firstName)}
                                    </span>
                                    <Typography.Text>
                                      {t('pages.shop.users.telegramId')}:{' '}
                                      {displayText(user.telegramId)}
                                    </Typography.Text>
                                  </div>
                                  <div className="shop-card-meta">
                                    <span>
                                      {t('pages.shop.users.user')}: {displayUsername(user.username)}
                                    </span>
                                    <span>
                                      {t('pages.shop.users.wallet')}: {money(user.balanceToman)}
                                    </span>
                                    <span>
                                      {t('pages.shop.dates')}: {date(user.createdAt)}
                                    </span>
                                  </div>
                                  <div className="shop-card-foot">
                                    <span className="shop-card-date">
                                      {t('pages.shop.updatedAt')}: {date(user.updatedAt)}
                                    </span>
                                    {renderUserActions(user)}
                                  </div>
                                </div>
                              ))
                            )}
                          </div>
                        </Spin>
                      ) : (
                        <Table<ShopUser>
                          rowKey="id"
                          columns={userColumns}
                          dataSource={users}
                          loading={usersQuery.isFetching}
                          scroll={{ x: 'max-content' }}
                          pagination={{ pageSize: 15, showSizeChanger: true }}
                          locale={{ emptyText: t('pages.shop.users.empty') }}
                        />
                      )}
                    </>
                  ),
                },
                {
                  key: 'settings',
                  label: (
                    <Space size={6}>
                      <CreditCardOutlined aria-hidden />
                      {t('pages.shop.tabs.settings')}
                    </Space>
                  ),
                  children: (
                    <>
                      <QueryErrorAlert
                        error={configQuery.error}
                        onRetry={() => void configQuery.refetch()}
                      />
                      <Card
                        type="inner"
                        style={{ maxWidth: 680 }}
                        title={
                          <Space>
                            <CreditCardOutlined aria-hidden />
                            {t('pages.shop.settings.title')}
                          </Space>
                        }
                      >
                        <Typography.Paragraph type="secondary">
                          {t('pages.shop.settings.descriptionText')}
                        </Typography.Paragraph>
                        <Form<ShopConfig>
                          form={configForm}
                          layout="vertical"
                          initialValues={DEFAULT_CONFIG}
                          onFinish={(values) =>
                            configMutation.mutate({
                              shopName: values.shopName.trim(),
                              cardNumber: values.cardNumber.trim(),
                              cardHolder: values.cardHolder.trim(),
                              currency: values.currency.trim(),
                              perGBPriceToman: Math.trunc(values.perGBPriceToman),
                              minCustomGB: Math.trunc(values.minCustomGB),
                              starUSD: values.starUSD,
                              starsEnabled: values.starsEnabled,
                              gramWallet: values.gramWallet.trim(),
                              gramApiKey: values.gramApiKey.trim(),
                              baleWalletEnabled: values.baleWalletEnabled,
                              baleWalletToken: values.baleWalletToken.trim(),
                              smsEnabled: values.smsEnabled,
                              smsToken: values.smsToken.trim(),
                              smsAutoDeliver: values.smsAutoDeliver,
                              smsAmountUnit: values.smsAmountUnit,
                              smsWindowHours: Math.trunc(values.smsWindowHours),
                              smsReminderEnabled: values.smsReminderEnabled,
                              smsReminderMinutes: Math.trunc(values.smsReminderMinutes),
                            })
                          }
                        >
                          <Form.Item
                            name="shopName"
                            label={t('pages.shop.settings.shopName')}
                            rules={[
                              {
                                required: true,
                                whitespace: true,
                                message: requiredMessage(t('pages.shop.settings.shopName')),
                              },
                            ]}
                          >
                            <Input maxLength={128} placeholder="HEDRA Shop" />
                          </Form.Item>
                          <Form.Item
                            name="minCustomGB"
                            label={t('pages.shop.settings.minCustomGB')}
                            rules={[
                              {
                                required: true,
                                message: requiredMessage(t('pages.shop.settings.minCustomGB')),
                              },
                            ]}
                          >
                            <InputNumber
                              style={{ width: '100%' }}
                              min={1}
                              precision={0}
                              addonAfter={t('pages.shop.gb')}
                            />
                          </Form.Item>
                          <Form.Item
                            name="perGBPriceToman"
                            label={t('pages.shop.settings.perGBPriceToman')}
                            rules={[
                              {
                                required: true,
                                message: requiredMessage(t('pages.shop.settings.perGBPriceToman')),
                              },
                            ]}
                          >
                            <InputNumber
                              style={{ width: '100%' }}
                              min={1}
                              precision={0}
                              addonAfter={t('pages.shop.toman')}
                            />
                          </Form.Item>
                          <Form.Item
                            name="cardNumber"
                            label={t('pages.shop.settings.cardNumber')}
                            rules={[
                              {
                                required: true,
                                whitespace: true,
                                message: requiredMessage(t('pages.shop.settings.cardNumber')),
                              },
                            ]}
                          >
                            <Input
                              inputMode="numeric"
                              autoComplete="off"
                              maxLength={32}
                              placeholder={t('pages.shop.settings.cardNumberPlaceholder')}
                            />
                          </Form.Item>
                          <Form.Item
                            name="cardHolder"
                            label={t('pages.shop.settings.cardHolder')}
                            rules={[
                              {
                                required: true,
                                whitespace: true,
                                message: requiredMessage(t('pages.shop.settings.cardHolder')),
                              },
                            ]}
                          >
                            <Input maxLength={100} autoComplete="name" />
                          </Form.Item>
                          <Form.Item
                            name="currency"
                            label={t('pages.shop.settings.currency')}
                            rules={[
                              {
                                required: true,
                                whitespace: true,
                                message: requiredMessage(t('pages.shop.settings.currency')),
                              },
                            ]}
                          >
                            <Input
                              maxLength={16}
                              placeholder={t('pages.shop.settings.currencyPlaceholder')}
                            />
                          </Form.Item>
                          <Typography.Title level={5} style={{ marginTop: 8 }}>
                            {t('pages.shop.settings.externalPayments')}
                          </Typography.Title>
                          <Form.Item
                            name="starsEnabled"
                            label={t('pages.shop.settings.starsEnabled')}
                            extra={t('pages.shop.settings.starsEnabledHelp')}
                            valuePropName="checked"
                          >
                            <Switch />
                          </Form.Item>
                          <Form.Item
                            name="starUSD"
                            label={t('pages.shop.settings.starUSD')}
                            extra={t('pages.shop.settings.starUSDHelp')}
                            rules={[
                              {
                                required: true,
                                message: requiredMessage(t('pages.shop.settings.starUSD')),
                              },
                            ]}
                          >
                            <InputNumber
                              style={{ width: '100%' }}
                              min={0.0001}
                              max={1000}
                              step={0.001}
                              precision={6}
                              addonAfter="USD"
                            />
                          </Form.Item>
                          <Form.Item
                            name="gramWallet"
                            label={t('pages.shop.settings.gramWallet')}
                            extra={t('pages.shop.settings.gramWalletHelp')}
                          >
                            <Input maxLength={67} autoComplete="off" placeholder="UQ..." />
                          </Form.Item>
                          <Form.Item
                            name="gramApiKey"
                            label={t('pages.shop.settings.gramApiKey')}
                            extra={t('pages.shop.settings.gramApiKeyHelp')}
                          >
                            <Input.Password
                              maxLength={256}
                              autoComplete="off"
                              placeholder="toncenter API key"
                            />
                          </Form.Item>
                          <Form.Item
                            name="baleWalletEnabled"
                            label={t('pages.shop.settings.baleWalletEnabled')}
                            extra={t('pages.shop.settings.baleWalletEnabledHelp')}
                            valuePropName="checked"
                          >
                            <Switch />
                          </Form.Item>
                          <Form.Item
                            name="baleWalletToken"
                            label={t('pages.shop.settings.baleWalletToken')}
                            extra={t('pages.shop.settings.baleWalletTokenHelp')}
                            rules={[
                              ({ getFieldValue }) => ({
                                validator(_, value) {
                                  const token = typeof value === 'string' ? value.trim() : '';
                                  if (!getFieldValue('baleWalletEnabled') || token !== '') {
                                    return Promise.resolve();
                                  }
                                  return Promise.reject(
                                    new Error(t('pages.shop.settings.baleWalletTokenHelp')),
                                  );
                                },
                              }),
                            ]}
                          >
                            <Input.Password
                              maxLength={256}
                              autoComplete="off"
                              placeholder="Bale wallet provider token"
                            />
                          </Form.Item>
                          <Typography.Title level={5} style={{ marginTop: 8 }}>
                            {t('pages.shop.settings.smsSection')}
                          </Typography.Title>
                          <Form.Item
                            name="smsEnabled"
                            label={t('pages.shop.settings.smsEnabled')}
                            extra={t('pages.shop.settings.smsEnabledHelp')}
                            valuePropName="checked"
                          >
                            <Switch />
                          </Form.Item>
                          <Form.Item
                            name="smsToken"
                            label={t('pages.shop.settings.smsToken')}
                            extra={t('pages.shop.settings.smsTokenHelp')}
                            rules={[
                              ({ getFieldValue }) => ({
                                validator(_, value) {
                                  const token = typeof value === 'string' ? value.trim() : '';
                                  if (!getFieldValue('smsEnabled') || token.length >= 16) {
                                    return Promise.resolve();
                                  }
                                  return Promise.reject(
                                    new Error(t('pages.shop.settings.smsTokenHelp')),
                                  );
                                },
                              }),
                            ]}
                          >
                            <Input.Password
                              maxLength={256}
                              autoComplete="off"
                              addonAfter={
                                <Button
                                  type="link"
                                  size="small"
                                  style={{ padding: 0, height: 'auto' }}
                                  onClick={() =>
                                    configForm.setFieldValue('smsToken', generateSmsToken())
                                  }
                                >
                                  {t('pages.shop.settings.smsGenerateToken')}
                                </Button>
                              }
                            />
                          </Form.Item>
                          <Form.Item
                            name="smsAmountUnit"
                            label={t('pages.shop.settings.smsAmountUnit')}
                            extra={t('pages.shop.settings.smsAmountUnitHelp')}
                          >
                            <Select
                              options={[
                                {
                                  value: 'rial',
                                  label: t('pages.shop.settings.smsUnitRial'),
                                },
                                {
                                  value: 'toman',
                                  label: t('pages.shop.settings.smsUnitToman'),
                                },
                              ]}
                            />
                          </Form.Item>
                          <Form.Item
                            name="smsAutoDeliver"
                            label={t('pages.shop.settings.smsAutoDeliver')}
                            extra={t('pages.shop.settings.smsAutoDeliverHelp')}
                            valuePropName="checked"
                          >
                            <Switch />
                          </Form.Item>
                          <Form.Item
                            name="smsWindowHours"
                            label={t('pages.shop.settings.smsWindowHours')}
                            extra={t('pages.shop.settings.smsWindowHoursHelp')}
                          >
                            <InputNumber min={1} max={720} step={1} style={{ width: '100%' }} />
                          </Form.Item>
                          <Form.Item
                            name="smsReminderEnabled"
                            label={t('pages.shop.settings.smsReminderEnabled')}
                            extra={t('pages.shop.settings.smsReminderEnabledHelp')}
                            valuePropName="checked"
                          >
                            <Switch />
                          </Form.Item>
                          <Form.Item
                            name="smsReminderMinutes"
                            label={t('pages.shop.settings.smsReminderMinutes')}
                            extra={t('pages.shop.settings.smsReminderMinutesHelp')}
                          >
                            <InputNumber min={1} max={1440} step={1} style={{ width: '100%' }} />
                          </Form.Item>
                          <Form.Item
                            label={t('pages.shop.settings.smsWebhookUrl')}
                            extra={t('pages.shop.settings.smsWebhookUrlHelp')}
                          >
                            <Typography.Text
                              code
                              copyable={{ text: smsWebhookUrl, tooltips: false }}
                              style={{ wordBreak: 'break-all' }}
                            >
                              {smsWebhookUrl}
                            </Typography.Text>
                          </Form.Item>
                          <Form.Item
                            label={t('pages.shop.settings.smsWebhookExample')}
                            extra={t('pages.shop.settings.smsWebhookExampleHelp')}
                          >
                            <Typography.Text code style={{ whiteSpace: 'pre-wrap' }}>
                              {`POST ${smsWebhookUrl}\nX-Shop-Sms-Token: <token>`}
                            </Typography.Text>
                          </Form.Item>
                          <Button
                            type="primary"
                            htmlType="submit"
                            loading={configMutation.isPending}
                            icon={<CreditCardOutlined aria-hidden />}
                          >
                            {t('pages.shop.save')}
                          </Button>
                        </Form>
                      </Card>
                    </>
                  ),
                },
              ]}
            />
          </Card>
        </Layout.Content>
      </Layout>

      <Modal
        title={editingPlan ? t('pages.shop.plans.edit') : t('pages.shop.plans.add')}
        open={planModalOpen}
        onCancel={() => setPlanModalOpen(false)}
        onOk={() => planForm.submit()}
        okText={editingPlan ? t('pages.shop.save') : t('pages.shop.create')}
        cancelText={t('pages.shop.cancel')}
        confirmLoading={savePlanMutation.isPending}
        cancelButtonProps={{ disabled: savePlanMutation.isPending }}
        maskClosable={!savePlanMutation.isPending}
        closable={!savePlanMutation.isPending}
        destroyOnHidden
        centered
        width="min(720px, calc(100vw - 32px))"
        styles={{ body: { maxHeight: 'calc(100vh - 180px)', overflowY: 'auto' } }}
      >
        <Form<PlanFormValues>
          form={planForm}
          layout="vertical"
          initialValues={DEFAULT_PLAN}
          preserve={false}
          onFinish={submitPlan}
          style={{ marginTop: 16 }}
        >
          <Row gutter={16}>
            <Col xs={24} sm={12}>
              <Form.Item name="platform" label={t('pages.shop.platform')}>
                <Select
                  options={[
                    { value: 'telegram', label: t('pages.shop.platformTelegram') },
                    { value: 'bale', label: t('pages.shop.platformBale') },
                  ]}
                />
              </Form.Item>
            </Col>
            <Col xs={24} sm={12}>
              <Form.Item
                name="name"
                label={t('pages.shop.plans.name')}
                rules={[
                  {
                    required: true,
                    whitespace: true,
                    message: requiredMessage(t('pages.shop.plans.name')),
                  },
                ]}
              >
                <Input maxLength={100} />
              </Form.Item>
            </Col>
            <Col xs={24} sm={12}>
              <Form.Item
                name="groupId"
                label={t('pages.shop.plans.inboundGroup')}
                rules={[
                  {
                    required: true,
                    message: requiredMessage(t('pages.shop.plans.inboundGroup')),
                  },
                ]}
              >
                <Select
                  showSearch
                  optionFilterProp="label"
                  loading={groupsQuery.isFetching}
                  placeholder={t('pages.shop.plans.selectInboundGroup')}
                  options={groups.map((group) => ({
                    value: group.id,
                    label: `${group.name} (${group.inboundCount})`,
                  }))}
                />
              </Form.Item>
            </Col>
          </Row>
          <Form.Item name="description" label={t('pages.shop.plans.descriptionLabel')}>
            <Input.TextArea rows={3} maxLength={500} showCount />
          </Form.Item>
          <Row gutter={16}>
            <Col xs={24} sm={8}>
              <Form.Item
                name="trafficGB"
                label={t('pages.shop.plans.trafficGB')}
                rules={[
                  {
                    required: true,
                    message: requiredMessage(t('pages.shop.plans.trafficGB')),
                  },
                  {
                    type: 'number',
                    min: 0,
                    message: t('pages.shop.validation.nonNegative', {
                      field: t('pages.shop.plans.trafficGB'),
                    }),
                  },
                ]}
              >
                <InputNumber
                  style={{ width: '100%' }}
                  min={0}
                  step={1}
                  precision={3}
                  addonAfter={t('pages.shop.gb')}
                />
              </Form.Item>
            </Col>
            <Col xs={24} sm={8}>
              <Form.Item
                name="durationDays"
                label={t('pages.shop.plans.durationDays')}
                rules={[
                  {
                    required: true,
                    message: requiredMessage(t('pages.shop.plans.durationDays')),
                  },
                  {
                    type: 'number',
                    min: 1,
                    message: t('pages.shop.validation.positive', {
                      field: t('pages.shop.plans.durationDays'),
                    }),
                  },
                ]}
              >
                <InputNumber style={{ width: '100%' }} min={1} step={1} precision={0} />
              </Form.Item>
            </Col>
            <Col xs={24} sm={8}>
              <Form.Item
                name="priceToman"
                label={t('pages.shop.plans.priceToman')}
                rules={[
                  {
                    required: true,
                    message: requiredMessage(t('pages.shop.plans.priceToman')),
                  },
                  {
                    type: 'number',
                    min: 0,
                    message: t('pages.shop.validation.nonNegative', {
                      field: t('pages.shop.plans.priceToman'),
                    }),
                  },
                ]}
              >
                <InputNumber
                  style={{ width: '100%' }}
                  min={0}
                  step={1000}
                  precision={0}
                  addonAfter={t('pages.shop.toman')}
                />
              </Form.Item>
            </Col>
          </Row>
          <Form.Item
            name="clientGroup"
            label={t('pages.shop.plans.clientGroup')}
            extra={t('pages.shop.plans.clientGroupHint')}
          >
            <Input allowClear maxLength={100} />
          </Form.Item>
          <Form.Item
            name="premiumEmoji"
            label={t('pages.shop.plans.premiumEmoji')}
            extra={t('pages.shop.plans.premiumEmojiHint')}
          >
            <AutoComplete
              options={PREMIUM_EMOJI_OPTIONS}
              allowClear
              placeholder="🔥 or custom_emoji_id"
              style={{ width: '100%' }}
            />
          </Form.Item>
          <Form.Item name="sortOrder" label={t('pages.shop.plans.sortOrder')}>
            <InputNumber style={{ width: '100%' }} min={0} precision={0} />
          </Form.Item>
          <Row gutter={16}>
            <Col xs={24} sm={12}>
              <Form.Item name="limitIp" label={t('pages.shop.plans.limitIp')}>
                <InputNumber style={{ width: '100%' }} min={0} max={10000} precision={0} />
              </Form.Item>
            </Col>
            <Col xs={24} sm={12}>
              <Form.Item name="limitHwid" label={t('pages.shop.plans.limitHwid')}>
                <InputNumber style={{ width: '100%' }} min={0} max={10000} precision={0} />
              </Form.Item>
            </Col>
          </Row>
          <Form.Item
            name="isTrial"
            label={t('pages.shop.plans.isTrial')}
            extra={t('pages.shop.plans.isTrialHint')}
            valuePropName="checked"
          >
            <Switch />
          </Form.Item>
          <Form.Item name="enable" label={t('pages.shop.enabled')} valuePropName="checked">
            <Switch
              checkedChildren={t('pages.shop.enabled')}
              unCheckedChildren={t('pages.shop.disabled')}
            />
          </Form.Item>
        </Form>
      </Modal>

      <Modal
        title={t('pages.shop.users.adjustBalance')}
        open={selectedUser !== null}
        onCancel={() => setSelectedUser(null)}
        onOk={() => balanceForm.submit()}
        okText={t('pages.shop.confirm')}
        cancelText={t('pages.shop.cancel')}
        confirmLoading={balanceMutation.isPending}
        cancelButtonProps={{ disabled: balanceMutation.isPending }}
        maskClosable={!balanceMutation.isPending}
        closable={!balanceMutation.isPending}
        destroyOnHidden
        centered
        width="min(520px, calc(100vw - 32px))"
      >
        <Form<BalanceFormValues>
          form={balanceForm}
          layout="vertical"
          preserve={false}
          initialValues={{ amountToman: null }}
          onFinish={submitBalance}
          style={{ marginTop: 16 }}
        >
          <Alert
            type="info"
            showIcon
            style={{ marginBottom: 16 }}
            title={t('pages.shop.users.balanceHint')}
          />
          <Typography.Paragraph>
            <Typography.Text strong>{displayText(selectedUser?.firstName)}</Typography.Text>
            <br />
            <Typography.Text type="secondary">
              {displayUsername(selectedUser?.username)} · {t('pages.shop.users.telegramId')}:{' '}
              {displayText(selectedUser?.telegramId)}
            </Typography.Text>
          </Typography.Paragraph>
          <Typography.Paragraph>
            {t('pages.shop.users.currentBalance')}:{' '}
            <Typography.Text strong>{money(selectedUser?.balanceToman)}</Typography.Text>
          </Typography.Paragraph>
          <Form.Item
            name="amountToman"
            label={t('pages.shop.users.amountDelta')}
            rules={[
              {
                required: true,
                message: requiredMessage(t('pages.shop.users.amountDelta')),
              },
              {
                validator: (_, value: number | null | undefined) => {
                  if (value === null || value === undefined) return Promise.resolve();
                  if (!Number.isInteger(value) || value === 0) {
                    return Promise.reject(
                      new Error(t('pages.shop.validation.signedNonZeroInteger')),
                    );
                  }
                  return Promise.resolve();
                },
              },
            ]}
          >
            <InputNumber
              style={{ width: '100%' }}
              precision={0}
              step={1000}
              placeholder={t('pages.shop.users.amountPlaceholder')}
              addonAfter={t('pages.shop.toman')}
            />
          </Form.Item>
          {projectedBalance !== null && numericDelta !== 0 && (
            <Typography.Paragraph>
              {t('pages.shop.users.newBalance')}:{' '}
              <Typography.Text strong type={projectedBalance < 0 ? 'danger' : undefined}>
                {money(projectedBalance)}
              </Typography.Text>
            </Typography.Paragraph>
          )}
        </Form>
      </Modal>
    </Layout>
  );
}
