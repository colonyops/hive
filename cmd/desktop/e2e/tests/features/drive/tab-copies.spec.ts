import type { Page } from "@playwright/test";
import { screenshotPath } from "../../../fixtures/paths.js";
import { expect, tag, test } from "../../../fixtures/test.js";

// serve.sh seeds the e2e/repo space with this plan (testdata/drive).
const planPath = "plans/2026-10-11-plan.md";
const planTitle = "E2E Drive Plan";

async function addPage(page: Page, view: "drive" | "tasks"): Promise<void> {
  await page.getByTestId("titlebar-add-tab").click();
  await page.getByTestId(`titlebar-add-tab-${view}`).click();
}

// The title bar and the menus that drop from it, for the screenshots.
async function shootTitleBar(
  page: Page,
  name: string,
  browserName: string,
): Promise<void> {
  const width = page.viewportSize()?.width ?? 1280;
  await page.screenshot({
    path: screenshotPath(`${name}-${browserName}.png`),
    clip: { x: 0, y: 0, width, height: 340 },
  });
}

test.describe(
  "title-bar tab copies",
  { tag: [tag.drive, tag.chromiumOnly] },
  () => {
    test("opens copies of Drive and Tasks from +, each with its own state and name, across a reload", async ({
      page,
      browserName,
    }) => {
      await page.goto("/");
      await expect(page.getByTestId("feed-item").first()).toBeVisible();

      await addPage(page, "drive");
      await expect(page).toHaveURL(/#\/drive$/);
      await addPage(page, "drive");
      await expect(page).toHaveURL(/#\/drive\/2$/);
      await expect(page.getByTestId("titlebar-tab-drive-2")).toHaveAttribute(
        "aria-label",
        "Drive 2",
      );

      await page.getByTestId("drive-page-space").click();
      await page.getByTestId("drive-page-space-option-e2e/repo").click();
      await page.getByTestId("drive-page-row-plans").click();
      await page.getByTestId(`drive-page-row-${planPath}`).click();
      await expect(page.getByTestId("drive-page-title")).toHaveText(planTitle);

      await page.getByTestId("titlebar-tab-drive").click();
      await expect(page).toHaveURL(/#\/drive$/);
      await page.getByTestId("titlebar-tab-drive-2").click();
      await expect(page).toHaveURL(/#\/drive\/2\?/);
      await expect(page.getByTestId("drive-page-title")).toHaveText(planTitle);

      await addPage(page, "tasks");
      await addPage(page, "tasks");
      await expect(page).toHaveURL(/#\/tasks\/2$/);
      await page.getByTestId("tasks-view-mode-board").click();
      await expect(page.getByTestId("tasks-view-mode-board")).toHaveAttribute(
        "aria-pressed",
        "true",
      );
      await page.getByTestId("titlebar-tab-tasks").click();
      await expect(page.getByTestId("tasks-view-mode-list")).toHaveAttribute(
        "aria-pressed",
        "true",
      );
      await page.getByTestId("titlebar-tab-tasks-2").click();
      await expect(page.getByTestId("tasks-view-mode-board")).toHaveAttribute(
        "aria-pressed",
        "true",
      );

      await page.getByTestId("titlebar-add-tab").click();
      await expect(page.getByTestId("titlebar-add-tab-menu")).toBeVisible();
      await shootTitleBar(page, "tab-copies-add-menu", browserName);
      await page.keyboard.press("Escape");

      await page
        .getByTestId("titlebar-tab-tasks-2-wrap")
        .click({ button: "right" });
      await expect(page.getByTestId("titlebar-tab-menu-rename")).toBeVisible();
      await shootTitleBar(page, "tab-copies-tab-menu", browserName);
      await page.getByTestId("titlebar-tab-menu-rename").click();
      await page
        .getByTestId("titlebar-tab-rename-input")
        .fill("Release triage");
      await page.getByTestId("titlebar-tab-rename-save").click();
      await expect(page.getByTestId("titlebar-tab-tasks-2")).toHaveAttribute(
        "aria-label",
        "Release triage",
      );

      await page
        .getByTestId("titlebar-tab-tasks-2-wrap")
        .click({ button: "right" });
      await expect(
        page.getByTestId("titlebar-tab-menu-reset-name"),
      ).toBeVisible();
      await shootTitleBar(page, "tab-copies-renamed", browserName);
      await page.keyboard.press("Escape");

      await page.reload();
      await expect(page.getByTestId("titlebar-tab-tasks-2")).toHaveAttribute(
        "aria-label",
        "Release triage",
      );
      await expect(page.getByTestId("tasks-view-mode-board")).toHaveAttribute(
        "aria-pressed",
        "true",
      );
      await page.getByTestId("titlebar-tab-drive-2").click();
      await expect(page.getByTestId("drive-page-title")).toHaveText(planTitle);
    });
  },
);
