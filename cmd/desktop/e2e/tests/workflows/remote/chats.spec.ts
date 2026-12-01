import { execFileSync } from "node:child_process";
import { type Page } from "@playwright/test";
import { serverURL } from "../../../fixtures/servers.js";
import { expect, resetServerState, tag, test } from "../../../fixtures/test.js";
import { mockTerminalAPI } from "../../../fixtures/terminal.js";
import { bindingID } from "../../../fixtures/wails.js";

// The Chats view against a real server: server-a from test/remote, whose
// daemon hosts its chats, reached over ssh through ChatCall. The fixture's
// claude is fake-claude, so a claude-ask workspace there starts a chat.
//
// The server build has no terminals, so the Chats area's availability is
// answered here and nothing attaches a pane: the chat is started on the server
// with its own CLI, and every other step goes through the app. test/remote
// covers a server chat's terminal over ssh.
const SSH_CONFIG_GLOB = "/tmp/hive-desktop-e2e.*/remote/ssh/config";
const DIR = `e2e-chats-${Date.now().toString(36)}`;
const WORKSPACE = `server-a:${DIR}`;

function onServer(command: string): string {
  const config = execFileSync("bash", ["-c", `ls ${SSH_CONFIG_GLOB} | head -1`])
    .toString()
    .trim();
  return execFileSync(
    "ssh",
    ["-F", config, "-T", "-o", "BatchMode=yes", "server-a", "--", command],
    {
      timeout: 20_000,
    },
  ).toString();
}

function chatsOnServer(): { id: string; name: string; pinnedAt: number }[] {
  return (
    JSON.parse(onServer(`hive chat list --workspace ${DIR}`)) as {
      chats: { id: string; name: string; pinnedAt: number }[];
    }
  ).chats;
}

// The Chats area answers unavailable in a build without terminals; the rest of
// its control plane is real.
async function stubAvailability(page: Page, services: string[]): Promise<void> {
  const ids = services.map((service) => bindingID(service, "Available"));
  const scratch = bindingID("terminalservice", "Scratch");
  await page.route("**/wails/runtime", async (route) => {
    const id = route.request().postDataJSON()?.args?.methodID;
    if (ids.includes(id))
      return route.fulfill({ json: { available: true, reason: "" } });
    if (id === scratch) return route.fulfill({ json: { slug: "", name: "" } });
    return route.fallback();
  });
}

function workspaceRow(page: Page) {
  return page.locator(
    `[data-testid="agents-sidebar-workspace-row"][data-dir="${WORKSPACE}"]`,
  );
}

function chatRow(page: Page) {
  return page.locator(
    `[data-testid="agents-sidebar-session-row"][data-workspace="${WORKSPACE}"]`,
  );
}

async function openChats(page: Page): Promise<void> {
  await stubAvailability(page, ["agentsservice"]);
  await page.goto("/#/workspaces");
  await expect(page.getByTestId("agents-workspace-sidebar")).toBeVisible();
}

async function chatAction(page: Page, testid: string): Promise<void> {
  await chatRow(page).hover();
  await chatRow(page).getByTestId("agents-sidebar-session-menu").click();
  await page.getByTestId(testid).click();
}

test.describe("chats on a server", { tag: [tag.chats, tag.critical] }, () => {
  test.use({ server: "remote", serverStateReset: "per-file" });
  test.describe.configure({ mode: "serial", retries: 0 });
  test.beforeAll(async ({ browserName }) => {
    await resetServerState(serverURL("remote", browserName));
  });
  test.afterAll(() => {
    try {
      for (const chat of chatsOnServer())
        onServer(`hive chat delete ${chat.id}`);
      onServer(
        `rm -rf "$(dirname "$(find "$HOME/.config/hive" -path '*/${DIR}/agent-workspace.yaml' | head -1)")"`,
      );
    } catch {
      // The journey deletes the chat; this only catches a run that stopped early.
    }
  });

  test.setTimeout(120_000);

  test("reports an offline server beside this machine and server-a", async ({
    page,
  }) => {
    await openChats(page);

    const servers = page.getByTestId("agents-sidebar-servers");
    await expect(servers).toContainText("gone offline", { timeout: 30_000 });
    await expect(servers).not.toContainText("server-a");
    await expect(
      page.getByTestId("toast").filter({ hasText: "gone is offline" }),
    ).toHaveCount(1);
  });

  test("creates a workspace on server-a from its own presets", async ({
    page,
  }) => {
    await openChats(page);
    await expect(page.getByTestId("agents-sidebar-servers")).toBeVisible({
      timeout: 30_000,
    });

    await page.getByTestId("agents-sidebar-menu-toggle").click();
    await page.getByTestId("agents-sidebar-new-workspace").click();
    await page.getByTestId("agent-workspace-editor-host").click();
    await page
      .getByTestId("agent-workspace-editor-host-option-server-a")
      .click();
    await page.getByTestId("agent-workspace-editor-command-preset").click();
    await page
      .getByTestId("agent-workspace-editor-command-preset-option-claude-ask")
      .click();
    await page.getByTestId("agent-workspace-editor-dir").fill(DIR);
    await page
      .getByTestId("agent-workspace-editor-name")
      .fill("E2E on server-a");
    await page.getByTestId("agent-workspace-editor-save").click();

    await expect(workspaceRow(page)).toBeVisible({ timeout: 30_000 });
    await expect(
      workspaceRow(page).getByTestId("agents-workspace-host"),
    ).toHaveAttribute("data-server", "server-a");
    expect(onServer("hive chat workspace list")).toContain(DIR);
  });

  test("renames, pins and deletes a chat on server-a", async ({ page }) => {
    onServer(`hive chat create --workspace ${DIR} --name first`);
    await openChats(page);
    await expect(workspaceRow(page)).toBeVisible({ timeout: 30_000 });
    if ((await workspaceRow(page).getAttribute("data-expanded")) !== "true") {
      await workspaceRow(page)
        .getByTestId("agents-sidebar-workspace-toggle")
        .click();
    }
    await expect(chatRow(page)).toHaveCount(1);
    await expect(chatRow(page)).toHaveAttribute("data-server", "server-a");

    await chatAction(page, "agents-sidebar-session-rename");
    await page.getByTestId("chat-rename-input").fill("renamed on server-a");
    await page.getByTestId("chat-rename-save").click();
    await expect(chatRow(page)).toContainText("renamed on server-a");
    expect(chatsOnServer().map((chat) => chat.name)).toEqual([
      "renamed on server-a",
    ]);

    await chatAction(page, "agents-sidebar-session-pin");
    await expect(
      chatRow(page).getByTestId("agents-sidebar-session-pinned"),
    ).toBeVisible();
    expect(chatsOnServer()[0].pinnedAt).toBeGreaterThan(0);

    await chatAction(page, "agents-sidebar-session-delete");
    await page
      .getByTestId("agents-sidebar-delete-session-confirmation-confirm")
      .click();
    await expect(chatRow(page)).toHaveCount(0);
    expect(chatsOnServer()).toEqual([]);
  });

  test("lists a pinned chat on server-a in Code with its host", async ({
    page,
  }) => {
    onServer(`hive chat create --workspace ${DIR} --name pinned --pin-to-code`);

    await stubAvailability(page, ["agentsservice", "terminalservice"]);
    // Code's own terminal calls are answered here; the chats control plane is real.
    await mockTerminalAPI(page, { "windows/list": { sessions: {} } });
    await page.route("**/api/terminal/agents/**", (route) => route.continue());
    await page.routeWebSocket("**/api/terminal/stream?*", () => {});
    await page.goto("/#/terminal");

    const row = page
      .locator('[data-testid="terminal-chat-row"]')
      .filter({ hasText: "pinned" });
    await expect(row).toBeVisible({ timeout: 30_000 });
    await expect(row.getByTestId("terminal-session-host")).toHaveAttribute(
      "data-server",
      "server-a",
    );
  });
});
