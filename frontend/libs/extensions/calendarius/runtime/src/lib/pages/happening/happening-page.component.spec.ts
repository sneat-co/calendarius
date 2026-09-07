import { CUSTOM_ELEMENTS_SCHEMA } from "@angular/core";
import { ComponentFixture, TestBed } from "@angular/core/testing";
import { ActivatedRoute, provideRouter } from "@angular/router";
import { of } from "rxjs";

import { HappeningPageComponent } from "./happening-page.component";
import {
  mockHappeningService,
  provideCalendariusMocks,
} from "../../testing/test-utils";

describe("RegularHappeningPage", () => {
  let component: HappeningPageComponent;
  let fixture: ComponentFixture<HappeningPageComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [HappeningPageComponent],
      providers: [provideRouter([]), ...provideCalendariusMocks()],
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

  it("should create", () => {
    expect(component).toBeTruthy();
  });

  it("loads the full happening on a cold URL entry", async () => {
    TestBed.resetTestingModule();
    mockHappeningService.watchHappeningByID.mockClear();
    await TestBed.configureTestingModule({
      imports: [HappeningPageComponent],
      providers: [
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
    expect(mockHappeningService.watchHappeningByID).toHaveBeenCalledWith(
      expect.objectContaining({ id: "space-1" }),
      "happening-1",
    );
  });
});
