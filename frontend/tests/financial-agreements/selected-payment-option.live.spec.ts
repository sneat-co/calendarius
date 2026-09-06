import { expect, test } from "@playwright/test";

function required(name: string): string {
  const value = process.env[name]?.trim();
  if (!value)
    throw new Error(`${name} is required for the real Calendarius journey`);
  return value;
}

test("select monthly pricing, cold reload, correct it, and retain history", async ({
  page,
  request,
}) => {
  test.skip(process.env["CALENDARIUS_E2E_FINANCIAL_AGREEMENT"] !== "1");
  const browserErrorSignals = new Set<string>();
  const browserErrorDetails = new Set<string>();
  const recordBrowserError = (message: string): void => {
    const angularCode = message.match(/NG\d+/)?.[0];
    if (angularCode) browserErrorSignals.add(angularCode);
    for (const token of [
      "ContactsSelectorService",
      "ContactsSelectorComponent",
      "ModalController",
      "CONTACTUS_SPACE_SERVICE",
      "ErrorLogger",
      "EnvironmentInjector",
      "NG0950",
      "Cannot assign to read only property",
      "Cannot read properties",
      "selectMode",
      "watchContactBriefs",
      "failed to present",
      "failed to create",
    ]) {
      if (message.includes(token)) browserErrorSignals.add(token);
    }
    if (
      message.includes("ContactsSelectorComponent") ||
      message.includes("ErrorLoggerService.logError")
    ) {
      browserErrorDetails.add(
        message
          .replace(/Bearer\s+\S+/gi, "Bearer [redacted]")
          .replace(/[\w.+-]+@[\w.-]+/g, "[email-redacted]")
          .replace(/https?:\/\/\S+/g, "[url-redacted]")
          .slice(0, 500),
      );
    }
  };
  page.on("pageerror", (error) => recordBrowserError(error.message));
  page.on("console", (message) => {
    if (message.type() === "error") recordBrowserError(message.text());
  });
  const apiBase = required("CALENDARIUS_E2E_API_BASE");
  const email = required("CALENDARIUS_E2E_EMAIL");
  const password = required("CALENDARIUS_E2E_PASSWORD");
  const suffix = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
  const auth = await request.post(
    required("CALENDARIUS_E2E_AUTH_SIGN_IN_URL"),
    {
      data: { email, password, returnSecureToken: true },
    },
  );
  expect(auth.ok(), `authentication HTTP ${auth.status()}`).toBeTruthy();
  const token = ((await auth.json()) as { idToken: string }).idToken;
  const post = async <T>(endpoint: string, data: unknown): Promise<T> => {
    const response = await request.post(new URL(endpoint, apiBase).href, {
      headers: { Authorization: `Bearer ${token}` },
      data,
    });
    expect(response.ok(), `${endpoint} HTTP ${response.status()}`).toBeTruthy();
    return response.json() as Promise<T>;
  };

  await post("users/init_user_record", {
    email,
    authProvider: "password",
    ianaTimezone: "Europe/Dublin",
  });
  const createdSpace = await post<{ space: { id: string } }>(
    "spaces/create_space",
    {
      type: "group",
      groupKind: "housemates",
      title: `Financial agreement acceptance ${suffix}`,
      requestID: `calendar-financial-agreement-${suffix}`,
    },
  );
  const spaceID = createdSpace.space.id;

  const counterpartyTitle = `Music school ${suffix}`;
  const counterparty = await post<{ id: string }>("contactus/create_contact", {
    spaceID,
    status: "active",
    type: "company",
    company: { title: counterpartyTitle, countryID: "IE" },
  });
  const month = new Date().toLocaleDateString("sv-SE", {
    year: "numeric",
    month: "2-digit",
  });
  const startDate = `${month}-01`;
  const happening = await post<{ id: string }>("happenings/create_happening", {
    spaceID,
    happening: {
      type: "recurring",
      status: "active",
      title: `Piano lessons ${suffix}`,
      slots: {
        weekly: {
          repeats: "weekly",
          weekdays: ["mo"],
          start: { date: startDate, time: "16:00" },
          end: { time: "17:00" },
        },
      },
      prices: [
        {
          id: "per-lesson",
          term: { unit: "single", length: 1 },
          amount: { currency: "EUR", value: 1500 },
        },
        {
          id: "monthly",
          term: { unit: "month", length: 1 },
          amount: { currency: "EUR", value: 4000 },
        },
      ],
    },
  });

  await page.context().addInitScript(
    ({ origin, api }) => {
      if (location.origin === origin)
        sessionStorage.setItem("sneat-app:local-api-base", api);
    },
    {
      origin: new URL(required("CALENDARIUS_E2E_BASE_URL")).origin,
      api: apiBase,
    },
  );
  await page.goto(`/login?apiBase=${encodeURIComponent(apiBase)}`);
  await page.locator('ion-segment-button[value="in"]').click();
  await page.locator('ion-input[name="email"] input').fill(email);
  await page.locator('ion-input[type="password"] input').fill(password);
  await page.getByRole("button", { name: /Sign in.*with password/ }).click();
  await page.waitForURL((url) => !url.pathname.includes("/login"));
  await page.goto(`/space/group/${spaceID}/happening/${happening.id}`);
  await expect(
    page.getByText("Choose payment option", { exact: true }),
  ).toBeVisible({ timeout: 30_000 });

  await page.locator("ion-select[label=Price]").click();
  await page
    .getByText(/40.*month/i)
    .last()
    .click();
  await page.locator("ion-alert").getByRole("button", { name: "OK" }).click();
  await page.getByRole("button", { name: "Choose contact" }).click();
  try {
    await expect(page.locator("ion-modal")).toBeVisible({ timeout: 10_000 });
  } catch (error) {
    console.error(
      `allowlisted-browser-errors=${JSON.stringify([...browserErrorSignals].sort())}`,
    );
    console.error(
      `allowlisted-browser-error-details=${JSON.stringify([...browserErrorDetails])}`,
    );
    throw error;
  }
  await page
    .getByRole("button", {
      name: new RegExp(`^${counterpartyTitle.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}`),
    })
    .click({ timeout: 10_000 });
  const modal = page.locator("ion-modal");
  if (await modal.getByRole("button", { name: /Choose|OK|Done/ }).count()) {
    await modal
      .getByRole("button", { name: /Choose|OK|Done/ })
      .last()
      .click();
  }
  await page.locator('ion-input[label="Quantity"] input').fill("1");
  await page.locator('ion-input[label="Starts"] input').fill(startDate);
  await page.getByRole("button", { name: "Save option" }).click();
  await expect(
    page.getByText("Payment option saved", { exact: true }),
  ).toBeVisible();

  await page.reload();
  await expect(
    page.getByText("Payment option saved", { exact: true }),
  ).toBeVisible();
  await expect(page.locator("ion-select[label=Price]")).toHaveAttribute(
    "value",
    "monthly",
  );
  await page.locator('ion-input[label="Quantity"] input').fill("2");
  await page.getByRole("button", { name: "Save option" }).click();
  await expect(
    page.getByText("Payment option saved", { exact: true }),
  ).toBeVisible();
  await page.locator('ion-input[label="Quantity"] input').fill("1");
  await page.getByRole("button", { name: "Save option" }).click();
  await expect(
    page.getByText("Payment option saved", { exact: true }),
  ).toBeVisible();

  const agreements = await post<{
    agreements: {
      agreementID: string;
      revision: number;
      acceptedPrice: { priceID: string; amount: { value: number } };
    }[];
  }>("happenings/financial_agreements_list", {
    ownerSpaceID: spaceID,
    happeningID,
    pageSize: 64,
  });
  const selected = agreements.agreements.find(
    (item) => item.acceptedPrice.priceID === "monthly",
  );
  expect(selected).toBeDefined();
  expect(selected).toMatchObject({
    revision: 3,
    acceptedPrice: { priceID: "monthly", amount: { value: 4000 } },
  });
  const history = await post<{ revisions: { revision: number }[] }>(
    "happenings/financial_agreements_read",
    {
      ownerSpaceID: spaceID,
      agreementID: selected!.agreementID,
      historyLimit: 10,
    },
  );
  expect(history.revisions.map((item) => item.revision)).toEqual([3, 2, 1]);
  await expect(page.getByText("Revision 3", { exact: true })).toBeVisible();
  await expect(page.getByText("Revision 2", { exact: true })).toBeVisible();
  await expect(page.getByText("Revision 1", { exact: true })).toBeVisible();
  const charges = await post<{
    charges: {
      agreementID: string;
      amountMinor?: number;
      acceptedPrice: { priceID: string };
    }[];
  }>("happenings/financial_agreement_charges", {
    reportingSpaceID: spaceID,
    fromMonthISO: month,
    months: 2,
    pageSize: 256,
  });
  expect(
    charges.charges.filter(
      (item) => item.agreementID === selected!.agreementID,
    ),
  ).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        acceptedPrice: { priceID: "monthly" },
        amountMinor: 4000,
      }),
    ]),
  );
  expect(
    charges.charges.some((item) => item.acceptedPrice.priceID === "per-lesson"),
  ).toBe(false);
});
