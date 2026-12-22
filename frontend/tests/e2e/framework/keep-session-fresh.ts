import { request } from "@playwright/test";
import * as fs from "fs";
import * as path from "path";
import { loginRequestContext } from "./sign-in";

const AUTH_FILE = path.join(__dirname, "../../../.auth/state.json");
const INTERVAL_MS = 10 * 60 * 1000;

// Access tokens last one hour and refresh tokens are single-use, so in a longer
// run the storage state the setup project saved stops working: the first
// context to refresh it signs every later one out. Sign the admin in again
// every few minutes and replace the saved cookies, so each context starts from
// a session of its own that is nearly new. The rest of the state stays as the
// setup project left it.
//
// Call from global setup, whose process lives for the whole run.
export function keepAdminSessionFresh(
  baseURL: string,
  email: string,
  password: string,
): void {
  setInterval(() => {
    refreshAdminSession(baseURL, email, password).catch((err) => {
      console.warn(`could not refresh the admin session: ${err}`);
    });
  }, INTERVAL_MS).unref();
}

async function refreshAdminSession(
  baseURL: string,
  email: string,
  password: string,
): Promise<void> {
  if (!fs.existsSync(AUTH_FILE)) return;
  const context = await request.newContext();
  try {
    await loginRequestContext(context, baseURL, email, password);
    const { cookies } = await context.storageState();
    const state = JSON.parse(fs.readFileSync(AUTH_FILE, "utf8"));
    // Rename so a spec never reads a half-written file.
    const next = `${AUTH_FILE}.next`;
    fs.writeFileSync(next, JSON.stringify({ ...state, cookies }));
    fs.renameSync(next, AUTH_FILE);
  } finally {
    await context.dispose();
  }
}
