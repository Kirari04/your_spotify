import { Code, ConnectError } from "@connectrpc/connect";

// These mirror internal/localauth so forms can explain a rule before the
// server applies it. The server's check is the one that counts.
export const minUsernameLength = 3;
export const maxUsernameLength = 32;
export const minPasswordLength = 8;
const maxPasswordBytes = 256;

export const usernameRule = `Use ${minUsernameLength} to ${maxUsernameLength} lowercase letters, digits, dots, hyphens or underscores, starting and ending with a letter or digit.`;
export const passwordRule = `Use at least ${minPasswordLength} characters.`;

export function normalizeUsername(input: string) {
  return input.trim().toLowerCase();
}

export function usernameProblem(input: string) {
  const username = normalizeUsername(input);
  if (!username) return "Choose a username.";
  const pattern = new RegExp(
    `^(?=.{${minUsernameLength},${maxUsernameLength}}$)[a-z0-9](?:[a-z0-9._-]*[a-z0-9])?$`,
  );
  return pattern.test(username) ? "" : usernameRule;
}

export function passwordProblem(password: string, repeated: string) {
  if (Array.from(password).length < minPasswordLength) return passwordRule;
  if (new TextEncoder().encode(password).length > maxPasswordBytes)
    return "Use a shorter password.";
  if (password !== repeated) return "The passwords do not match.";
  return "";
}

export function localLoginError(error: unknown, fallback: string) {
  const rpc = ConnectError.from(error);
  if (
    [
      Code.Unauthenticated,
      Code.ResourceExhausted,
      Code.InvalidArgument,
      Code.AlreadyExists,
      Code.NotFound,
    ].includes(rpc.code) &&
    rpc.rawMessage
  )
    return rpc.rawMessage;
  return fallback;
}
