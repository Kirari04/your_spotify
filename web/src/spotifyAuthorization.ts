import { timestampDate } from "@bufbuild/protobuf/wkt";

import type { SessionUser } from "./gen/yourspotify/v1/app_pb";
import { dateLocale, timeZoneOrLocal } from "./history/period";

const dayMs = 86_400_000;
// Spotify documents a 180-day refresh token lifetime for affected apps.
const lifetimeMs = 180 * dayMs;
export const spotifyReconnectLeadMs = 14 * dayMs;

export function spotifyAuthorizationExpiry(user: SessionUser) {
  const authorizedAt = user.spotifyAuthorizedAt;
  return authorizedAt
    ? new Date(timestampDate(authorizedAt).getTime() + lifetimeMs)
    : undefined;
}

export function formatSpotifyAuthorizationExpiry(
  expiry: Date,
  user: SessionUser,
) {
  return new Intl.DateTimeFormat(dateLocale(user.dateFormat), {
    dateStyle: "long",
    timeZone: timeZoneOrLocal(user.timezone),
  }).format(expiry);
}
