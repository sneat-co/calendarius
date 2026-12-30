import { HttpErrorResponse } from "@angular/common/http";
import { ComponentFixture, TestBed } from "@angular/core/testing";
import { IHappeningContext } from "@sneat/extension-calendarius-contract";
import { of, throwError } from "rxjs";
import { HappeningService } from "../../services/happening.service";
import { HappeningRsvpComponent } from "./happening-rsvp.component";

const event: IHappeningContext = {
  id: "existing-event",
  space: { id: "family1", type: "family" },
  brief: {
    title: "Private family event",
    type: "single",
    kind: "event",
    status: "active",
  },
};

describe("HappeningRsvpComponent", () => {
  let fixture: ComponentFixture<HappeningRsvpComponent>;
  const getRsvpEvent = vi.fn(() =>
    of({ id: event.id, spaceID: event.space.id }),
  );

  beforeEach(async () => {
    vi.clearAllMocks();
    await TestBed.configureTestingModule({
      imports: [HappeningRsvpComponent],
      providers: [{ provide: HappeningService, useValue: { getRsvpEvent } }],
    }).compileComponents();
    fixture = TestBed.createComponent(HappeningRsvpComponent);
    fixture.componentRef.setInput("happening", event);
    fixture.detectChanges();
  });

  function check(): void {
    const button: HTMLElement =
      fixture.nativeElement.querySelector("ion-button");
    button.click();
    fixture.detectChanges();
  }

  it("checks one event on click and uses the exact matching Space and ID", () => {
    expect(getRsvpEvent).not.toHaveBeenCalled();
    check();
    expect(getRsvpEvent).toHaveBeenCalledExactlyOnceWith(
      event.space.id,
      event.id,
    );
    const link: HTMLElement & { href?: string } = fixture.nativeElement.querySelector("a");
    expect(link.textContent).toContain("Manage RSVPs");
    expect(link.href).toBe(
      "https://rsvp.express/space/family/family1/events/existing-event",
    );
    expect(link.getAttribute("rel")).toBe("noopener noreferrer");
    expect(link.href).not.toContain(event.brief?.title);
    expect(document.activeElement).toBe(link);
    fixture.componentRef.setInput("happening", {
      ...event,
      id: "another-event",
    });
    fixture.detectChanges();
    expect(fixture.nativeElement.textContent).not.toContain("Manage RSVPs");
  });

  it("offers no invented link when Eventius returns a different Space", () => {
    getRsvpEvent.mockReturnValueOnce(
      of({ id: event.id, spaceID: "other-family" }),
    );
    check();
    expect(fixture.nativeElement.textContent).not.toContain("Manage RSVPs");
    expect(fixture.nativeElement.textContent).toContain(
      "unavailable for this calendar event",
    );
  });

  it("offers no duplicate occasion when there is no linked event", () => {
    getRsvpEvent.mockReturnValueOnce(
      throwError(() => new HttpErrorResponse({ status: 404 })),
    );
    check();
    expect(fixture.nativeElement.textContent).not.toContain("Manage RSVPs");
    expect(fixture.nativeElement.textContent).toContain(
      "unavailable for this calendar event",
    );
  });
});
