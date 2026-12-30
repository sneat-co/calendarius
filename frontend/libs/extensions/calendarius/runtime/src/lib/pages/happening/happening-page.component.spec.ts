import { CUSTOM_ELEMENTS_SCHEMA } from "@angular/core";
import { ComponentFixture, TestBed } from "@angular/core/testing";
import { ActivatedRoute, provideRouter } from "@angular/router";
import { of } from "rxjs";

import { SneatApiService } from "@sneat/api";
import { vi } from "vitest";
import { throwError } from "rxjs";
import {
  CalendarAvailability,
  HappeningPageComponent,
} from "./happening-page.component";
import {
  mockHappeningService,
  provideCalendariusMocks,
} from "../../testing/test-utils";

describe("RegularHappeningPage", () => {
  const post = vi.fn(() => of({ googleAvailable: false }));
  const api = { provide: SneatApiService, useValue: { post } };
  let component: HappeningPageComponent;
  let fixture: ComponentFixture<HappeningPageComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [HappeningPageComponent],
      providers: [api, provideRouter([]), ...provideCalendariusMocks()],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(HappeningPageComponent, {
        set: { imports: [], schemas: [CUSTOM_ELEMENTS_SCHEMA] },
      })
      .compileComponents();
  });

  beforeEach(() => {
    fixture = TestBed.createComponent(HappeningPageComponent);
    component = fixture.componentInstance;
  });

  it("checks only host capabilities once and retries a failed request", () => {
    post.mockClear();
    post
      .mockReturnValueOnce(throwError(() => new Error("offline")))
      .mockReturnValueOnce(of({ googleAvailable: true }));
    const availability = TestBed.inject(CalendarAvailability);
    availability.check("space1");
    expect(availability.google()).toBe(false);
    availability.check("space2");
    expect(availability.google()).toBe(true);
    availability.check("space3");
    expect(post).toHaveBeenCalledTimes(2);
    expect(post).toHaveBeenLastCalledWith("calendar/connections", {
      action: "availability",
      spaceID: "space2",
    });
  });

  it("should create", () => {
    expect(component).toBeTruthy();
  });

  it.each([true, false])(
    "loads a cold URL with Google availability %s",
    async (googleAvailable) => {
      post.mockClear();
      post.mockReturnValueOnce(of({ googleAvailable }));
      TestBed.resetTestingModule();
      mockHappeningService.watchHappeningByID.mockClear();
      await TestBed.configureTestingModule({
        imports: [HappeningPageComponent],
        providers: [
          api,
          provideRouter([]),
          ...provideCalendariusMocks(),
          {
            provide: ActivatedRoute,
            useValue: {
              params: of({ spaceID: "space-1", happeningID: "happening-1" }),
              paramMap: of({
                get: (key: string) =>
                  key === "spaceID"
                    ? "space-1"
                    : key === "happeningID"
                      ? "happening-1"
                      : null,
              }),
              queryParamMap: of({ get: () => null }),
              snapshot: {
                paramMap: { get: () => null },
                queryParamMap: { get: () => null },
              },
            },
          },
        ],
        schemas: [CUSTOM_ELEMENTS_SCHEMA],
      })
        .overrideComponent(HappeningPageComponent, {
          set: { imports: [], schemas: [CUSTOM_ELEMENTS_SCHEMA] },
        })
        .compileComponents();
      const coldFixture = TestBed.createComponent(HappeningPageComponent);
      coldFixture.detectChanges();
      await coldFixture.whenStable();
      coldFixture.detectChanges();
      expect(post).toHaveBeenCalledWith("calendar/connections", {
        spaceID: "space-1",
        action: "availability",
      });
      expect(
        !!coldFixture.nativeElement.querySelector("sneat-calendar-link"),
      ).toBe(googleAvailable);
      expect(mockHappeningService.watchHappeningByID).toHaveBeenCalledWith(
        expect.objectContaining({ id: "space-1" }),
        "happening-1",
      );
    },
  );
});
