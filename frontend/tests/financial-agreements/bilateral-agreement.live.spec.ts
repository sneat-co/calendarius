import { expect, test } from "@playwright/test";

function required(name: string): string {
  const value = process.env[name]?.trim();
  if (!value)
    throw new Error(`${name} is required for the real Calendarius journey`);
  return value;
}

/**
 * Contact-based financial-agreement journey: per the founder decision
 * ("No manual enter of space id. We have standard way of linking contacts
 * between spaces. We should use invitus or other way to connect same
 * logical contact across multiple spaces"), the owner Space (A) never
 * learns the counterpart's Space ID directly. Instead:
 *
 * 1. The owner creates a person contact and offers terms naming that
 *    contact as the other party.
 * 2. The contact is invited via Invitus with `memberRole: "customer"` --
 *    claiming it links `contact.userID` to the claiming user WITHOUT also
 *    granting that user membership of the owner's Space (unlike the
 *    default `member` role), which is what makes the final "non-member
 *    read denied" assertion below meaningful.
 * 3. The claiming user (U) has (or creates) their OWN, separate Space (B)
 *    and confirms the offer from there, via the space-agnostic
 *    `/payment-offer?owner=&agreement=` link the owner copies from the
 *    happening-prices card.
 *
 * Both sides confirm, the Budgetus-facing charges query shows matching
 * income/expense rows on each side (Space A income, Space B expense), and a
 * revoke by the counterpart clears the charges again. Also asserts the
 * counterpart's own Space (linked only via the contact, never made a member
 * of Space A) cannot read the owner's happening agreements list.
 */
test("owner offers terms to a linked contact, both confirm, charges appear on both sides, then revoke clears them", async ({
  page,
  request,
  browser,
}) => {
  test.skip(process.env["CALENDARIUS_E2E_FINANCIAL_AGREEMENT"] !== "1");
  test.setTimeout(300_000);

  const browserErrorSignals = new Set<string>();
  const recordBrowserError = (message: string): void => {
    const angularCode = message.match(/NG\d+/)?.[0];
    if (angularCode) browserErrorSignals.add(angularCode);
    for (const token of [
      "ErrorLogger",
      "EnvironmentInjector",
      "NG0950",
      "Cannot assign to read only property",
      "Cannot read properties",
      "readFinancialAgreementOffer",
      "confirmFinancialAgreement",
      "revokeFinancialAgreement",
    ]) {
      if (message.includes(token)) browserErrorSignals.add(token);
    }
  };

  const apiBase = required("CALENDARIUS_E2E_API_BASE");
  const baseUrl = required("CALENDARIUS_E2E_BASE_URL");
  const ownerEmail = required("CALENDARIUS_E2E_EMAIL");
  const ownerPassword = required("CALENDARIUS_E2E_PASSWORD");
  const counterpartEmail = required("CALENDARIUS_E2E_SECOND_EMAIL");
  const counterpartPassword = required("CALENDARIUS_E2E_SECOND_PASSWORD");
  const suffix = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;

  const signIn = async (email: string, password: string): Promise<string> => {
    const auth = await request.post(
      required("CALENDARIUS_E2E_AUTH_SIGN_IN_URL"),
      { data: { email, password, returnSecureToken: true } },
    );
    expect(auth.ok(), `authentication HTTP ${auth.status()}`).toBeTruthy();
    return ((await auth.json()) as { idToken: string }).idToken;
  };

  const postAs =
    (token: string) =>
    async <T>(
      endpoint: string,
      data: unknown,
      expectOk = true,
    ): Promise<{ status: number; body: T }> => {
      const response = await request.post(new URL(endpoint, apiBase).href, {
        headers: { Authorization: `Bearer ${token}` },
        data,
      });
      if (expectOk) {
        expect(
          response.ok(),
          `${endpoint} HTTP ${response.status()}`,
        ).toBeTruthy();
      }
      const text = await response.text();
      let body: T;
      try {
        body = JSON.parse(text) as T;
      } catch {
        // Error responses (e.g. 403 "unauthorized") are plain text.
        body = text as unknown as T;
      }
      return { status: response.status(), body };
    };

  const ownerToken = await signIn(ownerEmail, ownerPassword);
  const counterpartToken = await signIn(counterpartEmail, counterpartPassword);
  const ownerPost = postAs(ownerToken);
  const counterpartPost = postAs(counterpartToken);

  await ownerPost("users/init_user_record", {
    email: ownerEmail,
    authProvider: "password",
    ianaTimezone: "Europe/Dublin",
  });

  // --- Discover/create the counterpart's OWN Space (B), separate from the
  // owner's Space (A): their family Space if they have one, else a fresh
  // group Space. This never depends on -- or grants -- membership of A. ---
  const counterpartUser = await counterpartPost<{
    spaces?: Record<string, { title: string; type: string }>;
  }>("users/init_user_record", {
    email: counterpartEmail,
    authProvider: "password",
    ianaTimezone: "Europe/Dublin",
  });
  let counterpartSpaceID: string;
  let counterpartSpaceTitle: string;
  const familyEntry = Object.entries(counterpartUser.body.spaces ?? {}).find(
    ([, brief]) => brief.type === "family",
  );
  if (familyEntry) {
    counterpartSpaceID = familyEntry[0];
    counterpartSpaceTitle = familyEntry[1].title;
  } else {
    counterpartSpaceTitle = `Counterpart Space ${suffix}`;
    const created = await counterpartPost<{ space: { id: string } }>(
      "spaces/create_space",
      {
        type: "group",
        groupKind: "housemates",
        title: counterpartSpaceTitle,
        requestID: `calendar-contact-counterpart-${suffix}`,
      },
    );
    counterpartSpaceID = created.body.space.id;
  }

  const ownerSpace = await ownerPost<{ space: { id: string } }>(
    "spaces/create_space",
    {
      type: "group",
      groupKind: "housemates",
      title: `Bilateral agreement owner ${suffix}`,
      requestID: `calendar-bilateral-owner-${suffix}`,
    },
  );
  const ownerSpaceID = ownerSpace.body.space.id;

  // --- Owner creates the person contact and links it to the counterpart's
  // identity via Invitus, with `memberRole: "customer"` so claiming it sets
  // `contact.userID` WITHOUT granting Space-A membership. ---
  const contactTitle = `Counterpart contact ${suffix}`;
  const contact = await ownerPost<{ id: string }>("contactus/create_contact", {
    spaceID: ownerSpaceID,
    status: "active",
    type: "person",
    person: {
      type: "person",
      status: "active",
      title: contactTitle,
      names: { firstName: "Counterpart", fullName: contactTitle },
      gender: "unknown",
      ageGroup: "adult",
    },
  });
  const contactID = contact.body.id;

  const invite = await ownerPost<{ invite: { id: string; pin: string } }>(
    "invites/create_invite_for_member",
    {
      spaceID: ownerSpaceID,
      contactID,
      to: {
        contactID,
        channel: "email",
        address: `contact-${suffix}@example.com`,
      },
      memberRole: "customer",
      roles: [],
      send: false,
      message: "",
    },
  );

  await counterpartPost("invites/accept_personal_invite", {
    spaceID: ownerSpaceID,
    inviteID: invite.body.invite.id,
    pin: invite.body.invite.pin,
    operation: "accept",
  });

  const month = new Date().toLocaleDateString("sv-SE", {
    year: "numeric",
    month: "2-digit",
  });
  const startDate = `${month}-01`;
  const happening = await ownerPost<{ id: string }>(
    "happenings/create_happening",
    {
      spaceID: ownerSpaceID,
      happening: {
        type: "recurring",
        status: "active",
        title: `Shared costs ${suffix}`,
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
            id: "monthly",
            term: { unit: "month", length: 1 },
            amount: { currency: "EUR", value: 4000 },
          },
        ],
      },
    },
  );
  const happeningID = happening.body.id;

  // --- Owner browses to the happening, offers terms to the linked contact ---
  page.on("pageerror", (error) => recordBrowserError(error.message));
  page.on("console", (message) => {
    if (message.type() === "error") recordBrowserError(message.text());
  });
  await page.context().addInitScript(
    ({ origin, api }) => {
      if (location.origin === origin)
        sessionStorage.setItem("sneat-app:local-api-base", api);
    },
    { origin: new URL(baseUrl).origin, api: apiBase },
  );
  await page.goto(`/login?apiBase=${encodeURIComponent(apiBase)}`);
  await page.locator('ion-segment-button[value="in"]').click();
  await page.locator('ion-input[name="email"] input').fill(ownerEmail);
  await page.locator('ion-input[type="password"] input').fill(ownerPassword);
  await page.getByRole("button", { name: /Sign in.*with password/ }).click();
  await page.waitForURL((url) => !url.pathname.includes("/login"));
  await page.goto(`/space/group/${ownerSpaceID}/happening/${happeningID}`);
  await expect(
    page.getByText("Choose payment option", { exact: true }),
  ).toBeVisible({ timeout: 30_000 });

  await page.locator("ion-select[label=Price]").click();
  await page
    .getByText(/40.*month/i)
    .last()
    .click();
  await page.locator("ion-alert").getByRole("button", { name: "OK" }).click();
  // The owner's Space receives; the linked contact pays.
  await page
    .locator('ion-segment ion-segment-button[value="receiver"]')
    .click();
  await page.getByRole("button", { name: "Choose contact" }).click();
  // The picker row also carries a role badge ("Customer"), so match by row.
  await page
    .locator("ion-modal ion-item")
    .filter({ hasText: contactTitle })
    .first()
    .click({ timeout: 20_000 });
  await page.getByRole("button", { name: "Choose", exact: true }).click();
  await page.locator('ion-segment ion-segment-button[value="offered"]').click();
  await page.locator('ion-input[label="Starts"] input').fill(startDate);
  await page.getByRole("button", { name: "Offer terms" }).click();
  await expect(
    page.getByText(`Offered to ${contactTitle} · awaiting confirmation`, {
      exact: true,
    }),
  ).toBeVisible({ timeout: 15_000 });

  await page.getByRole("button", { name: "Confirm our side" }).click();
  await expect(page.getByRole("button", { name: "Withdraw" })).toBeVisible({
    timeout: 15_000,
  });
  // The overall agreement is still bilateral: our own confirmation alone
  // does not flip the state until the counterpart also confirms.
  await expect(
    page.getByText(`Offered to ${contactTitle} · awaiting confirmation`, {
      exact: true,
    }),
  ).toBeVisible();

  // Read the agreement id server-side to build the counterpart's offer link
  // the same way "Copy offer link" would.
  const agreements = await ownerPost<{
    agreements: { agreementID: string }[];
  }>("happenings/financial_agreements_list", {
    ownerSpaceID,
    happeningID,
    pageSize: 64,
  });
  const agreementID = agreements.body.agreements[0]?.agreementID;
  expect(agreementID).toBeDefined();

  // --- Counterpart signs in (second browser context), opens the
  // space-agnostic offer link, lands on their own Space (B) ---
  const counterpartContext = await browser.newContext();
  const counterpartPage = await counterpartContext.newPage();
  counterpartPage.on("pageerror", (error) => recordBrowserError(error.message));
  counterpartPage.on("console", (message) => {
    if (message.type() === "error") recordBrowserError(message.text());
  });
  await counterpartContext.addInitScript(
    ({ origin, api }) => {
      if (location.origin === origin)
        sessionStorage.setItem("sneat-app:local-api-base", api);
    },
    { origin: new URL(baseUrl).origin, api: apiBase },
  );
  await counterpartPage.goto(`/login?apiBase=${encodeURIComponent(apiBase)}`);
  await counterpartPage.locator('ion-segment-button[value="in"]').click();
  await counterpartPage
    .locator('ion-input[name="email"] input')
    .fill(counterpartEmail);
  await counterpartPage
    .locator('ion-input[type="password"] input')
    .fill(counterpartPassword);
  await counterpartPage
    .getByRole("button", { name: /Sign in.*with password/ })
    .click();
  await counterpartPage.waitForURL((url) => !url.pathname.includes("/login"));

  await counterpartPage.goto(
    `/payment-offer?owner=${ownerSpaceID}&agreement=${agreementID}`,
  );
  try {
    await counterpartPage.waitForURL(
      (url) => /\/space\/[^/]+\/[^/]+\/payment-offer/.test(url.pathname),
      { timeout: 5_000 },
    );
  } catch {
    // More than one candidate Space: the chooser is showing -- pick B.
    await counterpartPage
      .locator("ion-item", { hasText: counterpartSpaceTitle })
      .first()
      .click();
    await counterpartPage.waitForURL(
      (url) => /\/space\/[^/]+\/[^/]+\/payment-offer/.test(url.pathname),
      { timeout: 20_000 },
    );
  }
  expect(counterpartPage.url()).toContain(`/space/`);
  expect(counterpartPage.url()).toContain(counterpartSpaceID);

  await expect(
    counterpartPage.getByText(/Your Space pays\s*(EUR\s*|€)40\.00/),
  ).toBeVisible({
    timeout: 15_000,
  });
  await expect(
    counterpartPage.getByText("Offered", { exact: true }),
  ).toBeVisible();
  await counterpartPage.getByRole("button", { name: "Confirm" }).click();
  await expect(
    counterpartPage.getByText("Confirmed", { exact: true }),
  ).toBeVisible({
    timeout: 15_000,
  });

  // --- Owner reload shows Confirmed ---
  await page.reload();
  await expect(page.getByText("Confirmed", { exact: true })).toBeVisible({
    timeout: 15_000,
  });

  // --- Charges: counterpart's own Space sees an expense, owner's Space
  // sees the matching income, sharing one chargeID ---
  const counterpartCharges = await counterpartPost<{
    charges: { chargeID: string; direction: string; amountMinor: number }[];
  }>("happenings/financial_agreement_charges", {
    reportingSpaceID: counterpartSpaceID,
    fromMonthISO: month,
    months: 1,
    pageSize: 10,
  });
  expect(counterpartCharges.body.charges).toEqual(
    expect.arrayContaining([
      expect.objectContaining({ direction: "expense", amountMinor: 4000 }),
    ]),
  );
  const chargeID = counterpartCharges.body.charges.find(
    (item) => item.direction === "expense" && item.amountMinor === 4000,
  )?.chargeID;
  expect(chargeID).toBeDefined();

  const ownerCharges = await ownerPost<{
    charges: { chargeID: string; direction: string; amountMinor: number }[];
  }>("happenings/financial_agreement_charges", {
    reportingSpaceID: ownerSpaceID,
    fromMonthISO: month,
    months: 1,
    pageSize: 10,
  });
  expect(ownerCharges.body.charges).toEqual(
    expect.arrayContaining([
      expect.objectContaining({
        chargeID,
        direction: "income",
        amountMinor: 4000,
      }),
    ]),
  );

  // --- Counterpart revokes; owner reload shows Offered again; charge gone ---
  await counterpartPage.getByRole("button", { name: "Revoke" }).click();
  await expect(
    counterpartPage.getByText("Offered", { exact: true }),
  ).toBeVisible({
    timeout: 15_000,
  });

  await page.reload();
  await expect(
    page.getByText(`Offered to ${contactTitle} · awaiting confirmation`, {
      exact: true,
    }),
  ).toBeVisible({ timeout: 15_000 });

  const counterpartChargesAfterRevoke = await counterpartPost<{
    charges: unknown[];
  }>("happenings/financial_agreement_charges", {
    reportingSpaceID: counterpartSpaceID,
    fromMonthISO: month,
    months: 1,
    pageSize: 10,
  });
  expect(counterpartChargesAfterRevoke.body.charges).toEqual([]);

  // --- Counterpart's own Space (never a member of A -- only the contact is
  // linked to their identity) cannot read the owner's happening agreements ---
  const forbiddenList = await counterpartPost(
    "happenings/financial_agreements_list",
    { ownerSpaceID, happeningID, pageSize: 64 },
    false,
  );
  // The platform denies non-member Space reads with 401 (unauthorized) or 403.
  expect([401, 403]).toContain(forbiddenList.status);

  if (browserErrorSignals.size) {
    console.error(
      `allowlisted-browser-errors=${JSON.stringify([...browserErrorSignals].sort())}`,
    );
  }

  await counterpartContext.close();
});
