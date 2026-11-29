import { useCallback, useEffect, useState } from 'react';
import { HttpUtil } from '@/utils';

export interface ResellerIdentity {
  id: number;
  username: string;
  note?: string;
  groupIds?: number[];
  clientGroups?: string[];
}

interface ResellerMeResponse {
  reseller: boolean;
  id?: number;
  username?: string;
  note?: string;
  groupIds?: number[];
  clientGroups?: string[];
}

export interface ResellerContextValue {
  /** True when the session belongs to a reseller (not the panel admin). */
  isReseller: boolean;
  /** The logged-in reseller's identity, or null for the admin. */
  reseller: ResellerIdentity | null;
  /** The inbound-group ids the reseller owns. */
  groupIds: number[];
  /** The client-name group tags the reseller may see and assign. */
  clientGroups: string[];
  /** Re-reads the identity from the server. */
  refresh: () => Promise<void>;
}

/**
 * Resolves the current session's identity once and shares it across the panel.
 *
 * The backend is the only authority on what a reseller may see: every scoped
 * endpoint filters by the reseller's own groups. This hook only tells the
 * frontend which UI to render — the menu items, the read-only group page and
 * the group picker in the client form all follow it.
 */
export function useReseller(): ResellerContextValue {
  const [isReseller, setIsReseller] = useState(false);
  const [reseller, setReseller] = useState<ResellerIdentity | null>(null);
  const [groupIds, setGroupIds] = useState<number[]>([]);
  const [clientGroups, setClientGroups] = useState<string[]>([]);

  const refresh = useCallback(async () => {
    try {
      const msg = await HttpUtil.get<ResellerMeResponse>('/reseller/me');
      const data = msg.obj;
      if (data?.reseller) {
        setIsReseller(true);
        setReseller({
          id: data.id ?? 0,
          username: data.username ?? '',
          note: data.note,
          groupIds: data.groupIds ?? [],
          clientGroups: data.clientGroups ?? [],
        });
        setGroupIds(data.groupIds ?? []);
        setClientGroups(data.clientGroups ?? []);
      } else {
        setIsReseller(false);
        setReseller(null);
        setGroupIds([]);
        setClientGroups([]);
      }
    } catch {
      // A failed probe must not flip a reseller into an admin view: keep the
      // last known state and let the server reject anything out of scope.
    }
  }, []);

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      if (!cancelled) await refresh();
    })();
    return () => {
      cancelled = true;
    };
  }, [refresh]);

  return { isReseller, reseller, groupIds, clientGroups, refresh };
}

/** Returns just the flag for simple usages that only need to know whether
 *  the caller is a reseller. The full identity hook is useReseller. */
export function useIsReseller(): boolean {
  const { isReseller } = useReseller();
  return isReseller;
}
