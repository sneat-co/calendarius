import { HttpErrorResponse } from "@angular/common/http";
import { ComponentFixture, TestBed } from "@angular/core/testing";
import { ModalController } from "@ionic/angular";
import { ErrorLogger } from "@sneat/core";
import { ClassName } from "@sneat/ui";
import { of, throwError } from "rxjs";
import {
  HappeningService,
  IHappeningEditRequest,
  IHappeningEditView,
} from "../../services/happening.service";
import { HappeningTitleModalComponent } from "./happening-title-modal.component";

const original: IHappeningEditView = {
  spaceID: "test-space",
  happeningID: "test-happening",
  title: "Sunday lunch",
  summary: "Catch up",
  description: "Bring a dish.",
  scope: "single",
  revision: "original",
  canEdit: true,
  canReschedule: true,
  schedule: {
    startDate: "2027-01-03",
    startTime: "12:00",
    endDate: "2027-01-03",
    endTime: "13:00",
  },
};

function previewValues(request: IHappeningEditRequest): IHappeningEditView {
  return { ...original, ...request };
}

describe("HappeningTitleModalComponent", () => {
  let fixture: ComponentFixture<HappeningTitleModalComponent>;
  const get = vi.fn(() => of(original));
  const preview = vi.fn((request: IHappeningEditRequest) =>
    of(previewValues(request)),
  );
  const save = vi.fn((request: IHappeningEditRequest) =>
    of({ ...previewValues(request), revision: "saved" }),
  );
  const dismiss = vi.fn(() => Promise.resolve(true));

  beforeEach(async () => {
    vi.clearAllMocks();
    await TestBed.configureTestingModule({
      imports: [HappeningTitleModalComponent],
      providers: [
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        { provide: ModalController, useValue: { dismiss } },
      ],
    })
      .overrideComponent(HappeningTitleModalComponent, {
        set: {
          providers: [
            { provide: ClassName, useValue: "HappeningTitleModalComponent" },
            {
              provide: HappeningService,
              useValue: {
                getHappeningEdit: get,
                previewHappeningEdit: preview,
                saveHappeningEdit: save,
              },
            },
          ],
        },
      })
      .compileComponents();
  });

  async function open(): Promise<void> {
    fixture = TestBed.createComponent(HappeningTitleModalComponent);
    fixture.componentRef.setInput("happening", {
      id: original.happeningID,
      space: { id: original.spaceID },
    });
    fixture.componentRef.setInput("spaceTitle", "Family");
    fixture.detectChanges();
    await fixture.whenStable();
  }

  function click(label: string): void {
    const buttons = Array.from(
      fixture.nativeElement.querySelectorAll("ion-button"),
    ) as HTMLElement[];
    const button = buttons.find(
      (candidate) => candidate.textContent?.trim() === label,
    );
    expect(button).toBeDefined();
    button?.click();
    fixture.detectChanges();
  }

  function edit(field: string, value: string | boolean): void {
    const view = fixture.componentInstance as unknown as {
      form: { get(field: string): { setValue(value: string | boolean): void } };
    };
    view.form.get(field).setValue(value);
    fixture.detectChanges();
  }

  it("reviews explicit text clears and schedule edits before saving", async () => {
    await open();
    expect(get).toHaveBeenCalledWith({
      spaceID: original.spaceID,
      happeningID: original.happeningID,
    });
    expect(fixture.nativeElement.textContent).toContain("Family");
    edit("title", "Saturday lunch");
    edit("summary", "");
    edit("description", "");
    edit("startTime", "12:15");
    click("Review changes");
    expect(preview).toHaveBeenCalledWith({
      spaceID: original.spaceID,
      happeningID: original.happeningID,
      title: "Saturday lunch",
      summary: "",
      description: "",
      revision: original.revision,
      scope: "single",
      schedule: { ...original.schedule, startTime: "12:15" },
    });
    expect(fixture.nativeElement.textContent).toContain("Before");
    expect(fixture.nativeElement.textContent).toContain("After");
    expect(fixture.nativeElement.textContent).toContain("Bring a dish.");
    expect(save).not.toHaveBeenCalled();
    click("Save changes");
    expect(save).toHaveBeenCalledWith(preview.mock.calls[0][0]);
    expect(fixture.nativeElement.textContent).toContain("Changes saved.");
    expect(fixture.nativeElement.textContent).toContain("Saturday lunch");
    click("Done");
    expect(dismiss).toHaveBeenCalledWith(
      expect.objectContaining({ title: "Saturday lunch", revision: "saved" }),
      "saved",
      undefined,
    );
  });

  it("can cancel a reviewed edit without saving", async () => {
    await open();
    edit("title", "Draft title");
    click("Review changes");
    click("Back to edit");
    click("Review changes");
    expect(preview).toHaveBeenCalledTimes(2);
    expect(preview.mock.calls[1][0].title).toBe("Draft title");
    click("Cancel");
    expect(dismiss).toHaveBeenCalled();
    expect(save).not.toHaveBeenCalled();
  });

  it("prompts for an explicit series confirmation and hides the schedule editor", async () => {
    get.mockReturnValueOnce(
      of({
        ...original,
        scope: "series",
        schedule: undefined,
        canReschedule: false,
      }),
    );
    await open();
    expect(
      fixture.nativeElement.querySelector('[formcontrolname="startDate"]'),
    ).toBeNull();
    edit("title", "New series title");
    click("Review changes");
    expect(preview).not.toHaveBeenCalled();
    expect(fixture.nativeElement.textContent).toContain(
      "Apply to the entire series",
    );
    edit("series", true);
    click("Review changes");
    expect(preview).toHaveBeenCalledWith(
      expect.objectContaining({ title: "New series title", scope: "series" }),
    );
    expect(preview.mock.calls[0][0].schedule).toBeUndefined();
  });

  it("shows a stale conflict and loads the latest version for a fresh review", async () => {
    save.mockReturnValueOnce(
      throwError(() => new HttpErrorResponse({ status: 409 })),
    );
    await open();
    edit("title", "Draft title");
    click("Review changes");
    click("Save changes");
    expect(fixture.nativeElement.textContent).toContain(
      "changed while you were editing",
    );
    get.mockReturnValueOnce(
      of({ ...original, title: "New current title", revision: "new revision" }),
    );
    click("Reload latest");
    expect(fixture.nativeElement.textContent).toContain("New current title");
    edit("title", "Another edit");
    click("Review changes");
    expect(preview.mock.calls[1][0].revision).toBe("new revision");
    expect(save).toHaveBeenCalledTimes(1);
  });
});
