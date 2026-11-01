import { expect, type Page } from "@playwright/test";

// Grouping is a read view. Open the original fields before testing saves/IME.
export async function openReviewFields(page: Page) {
  await expect(page.locator(".segments")).toBeVisible();
  await expect(page.locator(".segments")).toHaveAttribute("aria-busy", "false");
  const edit = page
    .getByRole("button", { name: "Modifier les textes", exact: true })
    .first();
  if (await edit.count()) await edit.click();
}
