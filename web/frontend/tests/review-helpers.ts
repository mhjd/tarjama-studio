import { expect, type Page } from "@playwright/test";
import type { Project } from "../src/api";

export async function waitForReview(page: Page) {
  await expect(page.locator(".segments")).toBeVisible();
  await expect(page.locator(".segments")).toHaveAttribute("aria-busy", "false");
}

// Exercise Arabic draft behavior in the editable stage before bilingual review.
export async function keepArabicDrafts(page: Page) {
  await page.route(
    /\/api\/projects\/fixture(?:\/segments\/[^/?]+)?$/,
    async (route) => {
      const method = route.request().method();
      if (method !== "GET" && method !== "PATCH") return route.fallback();
      const response = await route.fetch();
      if (!response.ok()) return route.fulfill({ response });
      const data = await response.json();
      const project = data.project ?? data;
      project.stage = "arabic";
      // The synthetic fixture has already started the automatic translation.
      project.translation_source ||= project.arabic_version;
      await route.fulfill({ response, json: data });
    },
  );
}

// When a test replaces the project API data, replace that project's review too.
export async function mockReviewSubtitles(page: Page, snapshot: () => Project) {
  await page.route("**/api/projects/fixture/review-groups", async (route) => {
    const { version, generation, width, height, segments } = snapshot();
    await route.fulfill({
      json: {
        version,
        generation: generation ?? 0,
        width: width ?? 0,
        height: height ?? 0,
        groups: segments.map(
          ({ id, version, start_ms, end_ms, arabic, french }) => ({
            ids: [id],
            versions: [version],
            start_ms,
            end_ms,
            arabic,
            french,
          }),
        ),
      },
    });
  });
}
