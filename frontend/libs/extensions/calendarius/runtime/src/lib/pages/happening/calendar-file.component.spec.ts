import { TestBed } from "@angular/core/testing";
import { HappeningService } from "@sneat/extension-calendarius-ui";
import { Subject, of, throwError } from "rxjs";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CalendarFileComponent } from "./calendar-file.component";

describe("Calendar file", () => {
  function render(recurring = true) {
    const calendarFile = vi.fn();
    TestBed.configureTestingModule({
      imports: [CalendarFileComponent],
      providers: [{ provide: HappeningService, useValue: { calendarFile } }],
    });
    const fixture = TestBed.createComponent(CalendarFileComponent);
    const set = (id: string, status = "active") => {
      fixture.componentRef.setInput("happening", {
        id,
        space: { id: "family" },
        dbo: {
          type: recurring ? "recurring" : "single",
          status,
          title: "Secret",
          slots: recurring
            ? {
                s1: { weekdays: ["mo"], start: { time: "10:00" } },
                s2: { weekdays: ["fr"], start: { time: "13:00" } },
              }
            : { s1: { start: { date: "2026-04-04" } } },
        },
      });
      fixture.detectChanges();
    };
    set("lesson");
    const page: HTMLElement = fixture.nativeElement;
    const change = (selector: string, value: string) => {
      const element = page.querySelector<HTMLInputElement>(selector)!;
      element.value = value;
      element.dispatchEvent(
        new Event(element.tagName === "SELECT" ? "change" : "input"),
      );
      fixture.detectChanges();
    };
    const click = () => {
      page.querySelector<HTMLElement>("ion-button")!.click();
      fixture.detectChanges();
    };
    return { set, fixture, calendarFile, click, change, page };
  }

  afterEach(() => {
    history.replaceState(null, "");
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    vi.useRealTimers();
  });

  it("retains a dated selection through a refresh of the same happening", () => {
    history.replaceState(
      {
        calendarOccurrence: {
          spaceID: "family",
          happeningID: "lesson",
          slotID: "s2",
          originalDate: "2027-01-08",
          currentDate: "2027-01-09",
        },
      },
      "",
    );
    const { page, set, change, calendarFile, click } = render();
    expect(page.querySelectorAll("select")[0].value).toBe("date");
    expect(page.querySelectorAll("select")[1].value).toBe("s2");
    expect(page.querySelector("input")?.value).toBe("2027-01-08");
    expect(page.textContent).toContain("2027-01-09");
    change("input", "2027-01-15");
    const pending = new Subject<{ problem: string }>();
    calendarFile.mockReturnValue(pending);
    click();
    set("lesson");
    expect(pending.observed).toBe(true);
    pending.next({ problem: "Date cancelled" });
    set("lesson");
    expect(page.textContent).toContain("Date cancelled");
    expect(page.querySelector("input")?.value).toBe("2027-01-15");
  });

  it("explains overlap, validates original date, and sends only identifiers", () => {
    const { page, change, calendarFile, click } = render();
    expect(page.textContent).toContain("duplicate events");
    expect(page.textContent).toContain("won’t update");
    change("select", "date");
    change("label:nth-of-type(2) select", "s2");
    change("select", "all");
    change("select", "date");
    expect(page.querySelectorAll("select")[1].value).toBe("s2");
    click();
    expect(calendarFile).not.toHaveBeenCalled();
    expect(page.querySelector("[role=alert]")?.textContent).toContain(
      "originally",
    );
    change("input", "2027-01-08");
    calendarFile.mockReturnValue(of({ problem: "Date cancelled" }));
    click();
    expect(calendarFile).toHaveBeenCalledWith({
      spaceID: "family",
      happeningID: "lesson",
      slotID: "s2",
      originalDate: "2027-01-08",
    });
    expect(page.querySelector("[role=alert]")?.textContent).toContain(
      "Date cancelled",
    );
    expect(page.querySelector("input")?.value).toBe("2027-01-08");
  });

  it("ignores double taps and drops late data when the user navigates", () => {
    const { set, calendarFile, click, page } = render();
    const result = new Subject<{ content: string }>();
    calendarFile.mockReturnValue(result);
    click();
    click();
    expect(calendarFile).toHaveBeenCalledTimes(1);
    set("other", "canceled");
    expect(result.observed).toBe(false);
    expect(page.querySelector("details")).toBeNull();
  });

  it("saves a named calendar file, frees the URL and offers retry on error", () => {
    const { page, click, calendarFile } = render(false);
    expect(page.querySelector("select")).toBeNull();
    calendarFile.mockReturnValueOnce(
      throwError(() => new Error("private provider error")),
    );
    click();
    expect(page.querySelector("[role=alert]")?.textContent).toContain(
      "try again",
    );
    expect(page.textContent).not.toContain("private provider");
    vi.useFakeTimers();
    const createObjectURL = vi.fn().mockReturnValue("blob:file");
    const revokeObjectURL = vi.fn();
    vi.stubGlobal("URL", { createObjectURL, revokeObjectURL });
    const save = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(function (this: HTMLAnchorElement) {
        expect(this.download).toBe("happening.ics");
      });
    calendarFile.mockReturnValue(of({ content: "BEGIN:VCALENDAR" }));
    click();
    expect(save).toHaveBeenCalledOnce();
    expect(createObjectURL.mock.calls[0][0].type).toBe(
      "text/calendar;charset=utf-8",
    );
    expect(page.querySelector("a")).toBeNull();
    vi.advanceTimersByTime(60000);
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:file");
  });
});
