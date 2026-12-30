import { emptyCalendarFilter } from "../components/calendar-filter.service";
import { isSlotVisible } from "../components/calendar-slots";
import {
  CalendarSingleSlot, compactSingleSlots, longSingleSlots, singleRefIncludesDate, singleSlotOccursOn,
} from "./calendar-single-slots";

describe("one-off calendar projection", () => {
  it("uses explicit compact contact IDs without treating legacy missing IDs as unassigned", () => {
    const space = { id: "family" };
    const brief = {
      type: "single", kind: "event", title: "Repair café", status: "canceled",
      slots: { first: { repeats: "once", start: { date: "2027-01-03", time: "09:00" } } },
    } as const;
    const slots = compactSingleSlots(space, {
      known: { ...brief, contactIDs: ["alex"] },
      unassigned: { ...brief, contactIDs: [] },
      legacy: brief,
    });
    expect(slots.filter((slot) => isSlotVisible(slot, emptyCalendarFilter))).toHaveLength(3);
    for (const contact of ["alex", "alex@family", ""]) {
      expect(slots.filter((slot) => isSlotVisible(slot, { ...emptyCalendarFilter, contactIDs: [contact] }))
        .map(({ happening }) => happening.id)).toEqual([contact ? "known" : "unassigned"]);
    }
    expect(slots.filter((slot) => isSlotVisible(slot, { ...emptyCalendarFilter, contactIDs: ["alex@other"] }))).toEqual([]);
    expect(slots).toEqual(expect.arrayContaining([
      expect.objectContaining({ singleSummary: expect.objectContaining({ status: "canceled" }) }),
    ]));
  });

  it("uses the same eligible document contacts for full long and compact short slots", () => {
    const space = { id: "family" };
    const date = "2027-01-03";
    const dbo = {
      type: "single", kind: "event", title: "Repair café", status: "active",
      slots: { first: { repeats: "once", start: { date } } },
    } as const;
    const role = { participant: { created: { at: "2027-01-01T00:00:00Z", by: "user" } } };
    const known = {
      alex: { rolesOfItem: role },
      "alex@family": { rolesToItem: role },
      "blair@family": { rolesToItem: role },
      casey: { associated: true, rolesOfItem: {} },
    };
    const ignored = {
      "outsider@other": { rolesOfItem: role },
      shell: { rolesToItem: {}, rolesOfItem: {} },
      onlySubPath: { subPaths: { "slots/first": { rolesOfItem: role } } },
      "@family": { rolesToItem: role },
    };
    const long = longSingleSlots([
      { id: "known", space, dbo: { ...dbo, related: { contactus: { contacts: { ...known, ...ignored } } } } },
      { id: "unassigned", space, dbo: { ...dbo, related: { contactus: { contacts: ignored } } } },
    ], date);
    const short = compactSingleSlots(space, {
      known: { ...dbo, contactIDs: ["alex", "blair", "casey"] },
      unassigned: { ...dbo, contactIDs: [] },
    });
    for (const contact of ["alex", "alex@family", "blair", "casey", "casey@family", ""]) {
      const filter = { ...emptyCalendarFilter, contactIDs: [contact] };
      const matches = (rows: typeof short) => rows.filter((row) => isSlotVisible(row, filter)).map(({ happening }) => happening.id);
      expect(matches(long)).toEqual([contact ? "known" : "unassigned"]);
      expect(matches(short)).toEqual(matches(long));
    }
    for (const contact of ["outsider", "outsider@other", "alex@other", "shell", "onlySubPath"]) {
      const filter = { ...emptyCalendarFilter, contactIDs: [contact] };
      expect([...long, ...short].some((row) => isSlotVisible(row, filter))).toBe(false);
    }
  });

  it("keeps all stored short slots and the wire elapsed duration and zone", () => {
    const start = { date: "2027-04-04", time: "23:30" };
    const night = { repeats: "once", start, durationInMinutes: 120, timeZone: "Europe/Dublin", utcOffset: "+01:00" } as const;
    const rows = compactSingleSlots({ id: "family" }, {
      event: { type: "single", title: "Night market", status: "active", slots: { night, second: night, retired: null } },
    });
    expect(rows.map((row) => row.slot.id)).toEqual(["night", "second"]);
    expect(rows[0].slot).toMatchObject({ timeZone: "Europe/Dublin", utcOffset: "+01:00" });
    expect(rows[0].timing).toMatchObject({ start, durationMinutes: 120 });
    expect(rows[0].happening.dbo).toBeUndefined();
  });

  it("rejects undated, partial and reversed refs and uses inclusive bounds", () => {
    expect(singleRefIncludesDate({}, "2027-01-03")).toBe(false);
    expect(singleRefIncludesDate({ dateMin: "2027-01-03" }, "2027-01-03")).toBe(false);
    expect(singleRefIncludesDate({ dateMin: "2027-01-04", dateMax: "2027-01-03" }, "2027-01-03")).toBe(false);
    expect(singleRefIncludesDate({ dateMin: "2027-01-03", dateMax: "2027-01-10" }, "2027-01-10")).toBe(true);
  });

  it.each([
    ["all-day inclusive", { start: { date: "2027-01-03" }, end: { date: "2027-01-04" } }, "2027-01-04", true],
    ["midnight excluded", { start: { date: "2027-01-03", time: "23:00" }, end: { time: "00:00" } }, "2027-01-04", false],
    ["overnight included", { start: { date: "2027-01-03", time: "23:00" }, end: { time: "00:15" } }, "2027-01-04", true],
    ["zero-length starts that day", { start: { date: "2027-01-03", time: "23:00" }, end: { time: "23:00" } }, "2027-01-03", true],
    ["legacy clock overflow", { start: { date: "2027-01-03", time: "24:10" } }, "2027-01-04", true],
    ["elapsed time across DST", { start: { date: "2027-03-27", time: "23:30" }, durationInMinutes: 1450, timeZone: "Europe/Dublin" }, "2027-03-29", true],
    ["explicit end offset", { start: { date: "2027-01-03", time: "23:00" }, end: { date: "2027-01-03", time: "23:30" }, utcOffset: "+02:00", endUTCOffset: "-01:00" }, "2027-01-04", true],
  ] as const)("places a long slot correctly for %s", (_name, timing, date, expected) => {
    const slot: CalendarSingleSlot = { repeats: "once", ...timing };
    expect(singleSlotOccursOn(slot, date)).toBe(expected);
  });
});
