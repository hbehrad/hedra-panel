import { lazy } from 'react';
import type { ComponentType } from 'react';
import {
  ApiOutlined,
  AuditOutlined,
  ClusterOutlined,
  CrownOutlined,
  PieChartOutlined,
  DashboardOutlined,
  ExportOutlined,
  GlobalOutlined,
  ImportOutlined,
  SettingOutlined,
  SwapOutlined,
  TagsOutlined,
  TeamOutlined,
  ToolOutlined,
} from '@ant-design/icons';

const IndexPage = lazy(() => import('@/pages/index/IndexPage'));
const InboundsPage = lazy(() => import('@/pages/inbounds/InboundsPage'));
const InboundGroupsPage = lazy(() => import('@/pages/inbounds/groups/InboundGroupsPage'));
const ClientsPage = lazy(() => import('@/pages/clients/ClientsPage'));
const GroupsPage = lazy(() => import('@/pages/groups/GroupsPage'));
const ResellersPage = lazy(() => import('@/pages/admin/ResellersPage'));
const ActivityLogPage = lazy(() => import('@/pages/admin/ActivityLogPage'));
const GroupReportPage = lazy(() => import('@/pages/admin/GroupReportPage'));
const NodesPage = lazy(() => import('@/pages/nodes/NodesPage'));
const HostsPage = lazy(() => import('@/pages/hosts/HostsPage'));
const SettingsPage = lazy(() => import('@/pages/settings/SettingsPage'));
const XrayPage = lazy(() => import('@/pages/xray/XrayPage'));
const ApiDocsPage = lazy(() => import('@/pages/api-docs/ApiDocsPage'));
const SponsorsPage = lazy(() => import('@/pages/sponsors/SponsorsPage'));

export interface PanelRoute {
  path: string;
  titleKey: string;
  icon: ComponentType;
  component: ComponentType;
}

// The router, the sidebar, the page titles and the command palette all read this list, so a
// page cannot go missing from one of them.
export const PANEL_ROUTES: PanelRoute[] = [
  { path: '/', titleKey: 'menu.dashboard', icon: DashboardOutlined, component: IndexPage },
  { path: '/inbounds', titleKey: 'menu.inbounds', icon: ImportOutlined, component: InboundsPage },
  { path: '/inbound-groups', titleKey: 'menu.inboundGroups', icon: TagsOutlined, component: InboundGroupsPage },
  { path: '/clients', titleKey: 'menu.clients', icon: TeamOutlined, component: ClientsPage },
  { path: '/groups', titleKey: 'menu.groups', icon: ClusterOutlined, component: GroupsPage },
  { path: '/report/groups', titleKey: 'menu.groupReport', icon: PieChartOutlined, component: GroupReportPage },
  { path: '/resellers', titleKey: 'menu.resellers', icon: TeamOutlined, component: ResellersPage },
  { path: '/activity', titleKey: 'menu.activity', icon: AuditOutlined, component: ActivityLogPage },
  { path: '/nodes', titleKey: 'menu.nodes', icon: ClusterOutlined, component: NodesPage },
  { path: '/hosts', titleKey: 'menu.hosts', icon: GlobalOutlined, component: HostsPage },
  { path: '/outbound', titleKey: 'menu.outbounds', icon: ExportOutlined, component: XrayPage },
  { path: '/routing', titleKey: 'menu.routing', icon: SwapOutlined, component: XrayPage },
  { path: '/settings', titleKey: 'menu.settings', icon: SettingOutlined, component: SettingsPage },
  { path: '/xray', titleKey: 'menu.xray', icon: ToolOutlined, component: XrayPage },
  { path: '/api-docs', titleKey: 'menu.apiDocs', icon: ApiOutlined, component: ApiDocsPage },
  { path: '/sponsors', titleKey: 'menu.sponsors', icon: CrownOutlined, component: SponsorsPage },
];

export const PANEL_ROUTE_PATHS = PANEL_ROUTES.map((route) => route.path);

export const PANEL_TITLE_KEYS: Record<string, string> = Object.fromEntries(
  PANEL_ROUTES.map((route) => [route.path, route.titleKey]),
);
