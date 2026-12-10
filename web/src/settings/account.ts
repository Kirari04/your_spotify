import { create } from "@bufbuild/protobuf";
import { timestampDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, createClient } from "@connectrpc/connect";
import { useMutation, useQuery, type QueryKey } from "@tanstack/vue-query";
import { computed, ref, watch } from "vue";

import {
  expireSessionOn,
  fetchSession,
  historyKey,
  queryClient,
  sessionKey,
  transport,
} from "../api";
import {
  AccountService,
  GetAdminSettingsResponseSchema,
  ManageShareLinkRequest_Action,
  type GetAdminSettingsResponse,
  type GetLocalLoginResponse,
  type GetPreferencesResponse,
  type ListUsersResponse,
  type UpdateAdminSettingsRequest,
  type UpdatePreferencesRequest,
} from "../gen/yourspotify/v1/account_pb";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import { theme } from "../theme";

const client = createClient(AccountService, transport);

const accountKey = (id: string) => ["account", id] as const;
const preferencesKey = (id: string) => [...accountKey(id), "preferences"];
const localLoginKey = (id: string) => [...accountKey(id), "local-login"];
export const adminKey = (id: string) => [...accountKey(id), "admin"];
const adminSettingsKey = (id: string) => [...adminKey(id), "settings"];
const usersKey = (id: string) => [...adminKey(id), "users"];

const currentUser = () =>
  queryClient.getQueryData<SessionUser | null>(sessionKey);
let owner = currentUser()?.id;
let admin = currentUser()?.admin;
let sessionLifetime = new AbortController();
let adminLifetime = new AbortController();

function forget(key: QueryKey) {
  void queryClient.cancelQueries({ queryKey: key });
  queryClient.removeQueries({ queryKey: key });
}

queryClient.getQueryCache().subscribe(({ query }) => {
  if (query.queryKey[0] !== sessionKey[0]) return;
  const user = currentUser();
  if (owner !== user?.id) {
    const previous = owner;
    owner = user?.id;
    sessionLifetime.abort();
    sessionLifetime = new AbortController();
    if (previous) forget(accountKey(previous));
  } else if (owner && admin && !user?.admin) {
    adminLifetime.abort();
    adminLifetime = new AbortController();
    forget(adminKey(owner));
  }
  admin = user?.admin;
});

export function useSettingsSession() {
  return useQuery({
    queryKey: sessionKey,
    queryFn: ({ signal }) => fetchSession(signal),
  }).data;
}

export function useAccountQuery<T>(
  key: (id: string) => QueryKey,
  request: (signal: AbortSignal) => Promise<T>,
  adminOnly = false,
  refresh?: (data: T | undefined) => number | false,
) {
  const user = useSettingsSession();
  return useQuery<T>({
    queryKey: computed(() => key(user.value?.id ?? "")),
    enabled: computed(() => !!user.value && (!adminOnly || user.value.admin)),
    refetchInterval: refresh && ((query) => refresh(query.state.data)),
    queryFn: async ({ signal }) => {
      try {
        return await request(signal);
      } catch (error) {
        if (!signal.aborted) {
          expireSessionOn(error);
          if (
            adminOnly &&
            ConnectError.from(error).code === Code.PermissionDenied
          ) {
            void queryClient.invalidateQueries({ queryKey: sessionKey });
          }
        }
        throw error;
      }
    },
  });
}

const trackingRefreshInterval = () => 60_000;

export function useAccountPreferences(watchTracking = false) {
  return useAccountQuery(
    preferencesKey,
    (signal) => client.getPreferences({}, { signal }),
    false,
    watchTracking ? trackingRefreshInterval : undefined,
  );
}

export function refreshTrackingImportRanges(id: string) {
  return Promise.all([
    queryClient.invalidateQueries({ queryKey: preferencesKey(id) }),
    queryClient.invalidateQueries({ queryKey: usersKey(id) }),
  ]);
}

export function useLocalLogin() {
  return useAccountQuery(localLoginKey, (signal) =>
    client.getLocalLogin({}, { signal }),
  );
}

export function useSetLocalLogin() {
  return useAccountMutation(
    async (input: { username: string; password: string }, id, signal) => {
      const { username } = await client.setLocalLogin(input, { signal });
      signal.throwIfAborted();
      await commitCache<GetLocalLoginResponse>(
        localLoginKey(id),
        signal,
        (data) =>
          data ? { ...data, username, suggestedUsername: "" } : undefined,
      );
      if (currentUser()?.admin)
        void queryClient.invalidateQueries({ queryKey: usersKey(id) });
    },
  );
}

export function useAdminSettings() {
  return useAccountQuery(
    adminSettingsKey,
    (signal) => client.getAdminSettings({}, { signal }),
    true,
  );
}

export function useAdminUsers(watchTracking = false) {
  return useAccountQuery(
    usersKey,
    (signal) => client.listUsers({}, { signal }),
    true,
    watchTracking ? trackingRefreshInterval : undefined,
  );
}

export function syncAccountTheme() {
  const user = useSettingsSession();
  const preferences = useAccountPreferences();
  watch(
    [user, preferences.data],
    ([session, data], [previous]) => {
      const choice = data?.preferences?.theme;
      if (choice)
        theme.value =
          choice === "light" || choice === "dark" ? choice : "system";
      else if (session === null || (previous && previous.id !== session?.id))
        theme.value = "system";
    },
    { immediate: true },
  );
}

export function useAccountMutation<Input>(
  action: (input: Input, id: string, signal: AbortSignal) => Promise<void>,
  adminOnly = false,
) {
  const mutation = useMutation({
    scope: { id: "account-settings" },
    mutationFn: async ({
      input,
      id,
      signal,
    }: {
      input: Input;
      id: string;
      signal: AbortSignal;
    }) => {
      signal.throwIfAborted();
      try {
        await action(input, id, signal);
      } catch (error) {
        if (!signal.aborted) {
          expireSessionOn(error);
          if (
            adminOnly &&
            ConnectError.from(error).code === Code.PermissionDenied
          ) {
            void queryClient.invalidateQueries({ queryKey: sessionKey });
          }
        }
        throw error;
      }
    },
  });
  return {
    ...mutation,
    mutateAsync: (input: Input) => {
      const user = currentUser();
      if (!user || (adminOnly && !user.admin)) {
        return Promise.reject(
          new ConnectError("Your access has changed.", Code.PermissionDenied),
        );
      }
      const signal = adminOnly
        ? AbortSignal.any([sessionLifetime.signal, adminLifetime.signal])
        : sessionLifetime.signal;
      return mutation.mutateAsync({ input, id: user.id, signal });
    },
  };
}

async function commitCache<T>(
  key: QueryKey,
  signal: AbortSignal,
  update: (previous: T | undefined) => T | undefined,
) {
  await queryClient.cancelQueries({ queryKey: key });
  signal.throwIfAborted();
  queryClient.setQueryData<T>(key, update);
}

async function updateSession(
  id: string,
  signal: AbortSignal,
  fields: Partial<SessionUser>,
) {
  await commitCache<SessionUser | null>(sessionKey, signal, (user) =>
    user?.id === id ? { ...user, ...fields } : user,
  );
  void queryClient.invalidateQueries({ queryKey: sessionKey });
}

export function useSavePreferences() {
  return useAccountMutation(
    async (patch: Partial<UpdatePreferencesRequest>, id, signal) => {
      const { preferences } = await client.updatePreferences(patch, { signal });
      signal.throwIfAborted();
      if (!preferences) throw new Error("Missing preferences");
      await commitCache<GetPreferencesResponse>(
        preferencesKey(id),
        signal,
        (data) => (data ? { ...data, preferences } : undefined),
      );
      if (!queryClient.getQueryData(preferencesKey(id))) {
        void queryClient.invalidateQueries({ queryKey: preferencesKey(id) });
      }
      if (patch.theme !== undefined) {
        const choice = preferences.theme;
        theme.value =
          choice === "dark" || choice === "light" ? choice : "system";
      }
      if (
        patch.timezone !== undefined ||
        patch.weekStartsOn !== undefined ||
        patch.dateFormat !== undefined
      ) {
        await updateSession(id, signal, {
          dateFormat: preferences.dateFormat,
          weekStartsOn: preferences.weekStartsOn,
          // Clearing the override uses the effective server time zone from GetSession.
          ...(preferences.timezone ? { timezone: preferences.timezone } : {}),
        });
        const queryKey = [...historyKey, id];
        await queryClient.cancelQueries({ queryKey });
        if (!signal.aborted) void queryClient.invalidateQueries({ queryKey });
      }
    },
  );
}

export function useSaveTheme() {
  const mutation = useSavePreferences();
  return {
    ...mutation,
    saveTheme: (choice: "system" | "dark" | "light") =>
      mutation.mutateAsync({ theme: choice === "system" ? "follow" : choice }),
  };
}

export function useChangeDisplayName() {
  return useAccountMutation(async (name: string, id, signal) => {
    const { displayName } = await client.changeDisplayName(
      { displayName: name },
      { signal },
    );
    signal.throwIfAborted();
    await commitCache<GetPreferencesResponse>(
      preferencesKey(id),
      signal,
      (data) => (data ? { ...data, displayName } : undefined),
    );
    await updateSession(id, signal, { displayName });
    if (currentUser()?.admin)
      void queryClient.invalidateQueries({ queryKey: usersKey(id) });
  });
}

export function useManageShareLink() {
  return useAccountMutation(
    async (action: ManageShareLinkRequest_Action, id, signal) => {
      const { shareToken } = await client.manageShareLink(
        { action },
        { signal },
      );
      signal.throwIfAborted();
      await commitCache<GetPreferencesResponse>(
        preferencesKey(id),
        signal,
        (data) => (data ? { ...data, shareToken } : undefined),
      );
    },
  );
}

export function useSaveAdminSettings() {
  return useAccountMutation(
    async (patch: Partial<UpdateAdminSettingsRequest>, id, signal) => {
      const data = await client.updateAdminSettings(patch, { signal });
      signal.throwIfAborted();
      if (!data.settings) throw new Error("Missing admin settings");
      await commitCache<GetAdminSettingsResponse>(
        adminSettingsKey(id),
        signal,
        () =>
          create(GetAdminSettingsResponseSchema, { settings: data.settings }),
      );
    },
    true,
  );
}

export type UserAction =
  | { kind: "role"; id: string; admin: boolean }
  | { kind: "delete"; id: string };

export function useManageUsers() {
  return useAccountMutation(async (action: UserAction, id, signal) => {
    if (action.kind === "role") {
      await client.setUserAdmin(
        { id: action.id, admin: action.admin },
        { signal },
      );
    } else {
      await client.deleteUser({ id: action.id }, { signal });
    }
    signal.throwIfAborted();
    if (action.id === id) {
      if (action.kind === "delete") {
        await queryClient.cancelQueries({ queryKey: sessionKey });
        signal.throwIfAborted();
        queryClient.setQueryData(sessionKey, null);
      } else {
        await updateSession(id, signal, { admin: action.admin });
      }
      return;
    }
    await commitCache<ListUsersResponse>(usersKey(id), signal, (data) => {
      if (!data) return;
      return {
        ...data,
        users:
          action.kind === "delete"
            ? data.users.filter((user) => user.id !== action.id)
            : data.users.map((user) =>
                user.id === action.id ? { ...user, admin: action.admin } : user,
              ),
      };
    });
  }, true);
}

export function useCreateResetLink() {
  const result = ref<{ url: string; expiresAt?: Date }>();
  const mutation = useAccountMutation(async (account: string, _id, signal) => {
    const { url, expiresAt } = await client.createPasswordResetLink(
      { id: account },
      { signal },
    );
    signal.throwIfAborted();
    result.value = {
      url,
      expiresAt: expiresAt ? timestampDate(expiresAt) : undefined,
    };
  }, true);
  return { ...mutation, result };
}

export function settingsError(error: unknown, fallback: string) {
  const rpc = ConnectError.from(error);
  if (rpc.code === Code.Unauthenticated)
    return "Your session has expired. Log in to continue.";
  if (rpc.code === Code.PermissionDenied)
    return "You no longer have permission to make this change.";
  if (
    [
      Code.InvalidArgument,
      Code.FailedPrecondition,
      Code.NotFound,
      Code.AlreadyExists,
    ].includes(rpc.code) &&
    rpc.rawMessage
  ) {
    return rpc.rawMessage;
  }
  return fallback;
}
