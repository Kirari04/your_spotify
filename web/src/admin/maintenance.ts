import { timestampDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import { createClient } from "@connectrpc/connect";
import { computed, type Ref } from "vue";

import { queryClient, transport } from "../api";
import { MaintenanceService } from "../gen/yourspotify/v1/maintenance_pb";
import {
  adminKey,
  useAccountMutation,
  useAccountQuery,
} from "../settings/account";
import { appVersion } from "../version";
import { updateState } from "./update";

const client = createClient(MaintenanceService, transport);
const key = (id: string) => [...adminKey(id), "maintenance"];

export const lookupRunning = (state: string) =>
  ["running", "budget", "rate-limited", "retry"].includes(state);

export function useISRCStatus() {
  return useAccountQuery(
    (id) => [...key(id), "status"],
    (signal) => client.getISRCStatus({}, { signal }),
    true,
    (status) =>
      status?.applying
        ? 3_000
        : status && lookupRunning(status.lookupState)
          ? 30_000
          : false,
  );
}

export function useISRCPreview(after: Ref<string>) {
  return useAccountQuery(
    (id) => [...key(id), "preview", after.value],
    (signal) => client.previewISRCMerge({ afterIsrc: after.value }, { signal }),
    true,
  );
}

export function useISRCCommand() {
  return useAccountMutation(
    async (command: "start" | "pause" | "apply", id, signal) => {
      switch (command) {
        case "start":
          await client.startISRCLookup({}, { signal });
          break;
        case "pause":
          await client.pauseISRCLookup({}, { signal });
          break;
        case "apply":
          await client.applyISRCMerge({ confirmed: true }, { signal });
          break;
      }
      signal.throwIfAborted();
      await queryClient.invalidateQueries({ queryKey: [...key(id), "status"] });
    },
    true,
  );
}

export function useSpotifyUsage() {
  return useAccountQuery(
    (id) => [...key(id), "spotify-usage"],
    (signal) => client.getSpotifyUsage({}, { signal }),
    true,
    () => 60_000,
  );
}

export function useInstanceStatus() {
  return useAccountQuery(
    (id) => [...key(id), "instance"],
    (signal) => client.getInstanceStatus({}, { signal }),
    true,
    () => 60_000,
  );
}

export function utcDate(at?: Timestamp) {
  return at
    ? timestampDate(at).toLocaleString(undefined, {
        dateStyle: "medium",
        timeStyle: "short",
        timeZone: "UTC",
      })
    : "";
}

/** The newest release and how it compares with this build, for admins. */
export function useUpdateStatus() {
  const query = useAccountQuery(
    (id) => [...key(id), "update"],
    (signal) => client.getUpdateStatus({}, { signal }),
    true,
    // The server checks twice a day. Look again soon while the first check
    // is still running after a restart.
    (status) =>
      status?.enabled && !status.checkedAt && !status.failedAt
        ? 30_000
        : 3_600_000,
  );
  const state = computed(() => updateState(query.data.value, appVersion));
  return { query, state };
}
