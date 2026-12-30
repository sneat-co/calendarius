import { TestBed } from "@angular/core/testing";
import { SneatApiService } from "@sneat/api";
import { SneatAuthStateService } from "@sneat/auth-core";
import { BehaviorSubject, of, Subject, throwError } from "rxjs";
import { describe, expect, it, vi } from "vitest";
import { CalendarLinkComponent } from "./calendar-link.component";

function render() {
  const post = vi.fn();
  const authUser = new BehaviorSubject({ uid: "a" });
  TestBed.configureTestingModule({
    imports: [CalendarLinkComponent],
    providers: [
      { provide: SneatAuthStateService, useValue: { authUser } },
      { provide: SneatApiService, useValue: { post } },
    ],
  });
  const fixture = TestBed.createComponent(CalendarLinkComponent);
  for (const [key, value] of Object.entries({
    connectionID: "g",
    reference: "opaque",
    spaceID: "f",
    spaceTitle: "Family",
    targets: [{ title: "Local", id: "h", start: "Tuesday" }],
    repeated: true,
  }))
    fixture.componentRef.setInput(key, value);
  fixture.detectChanges();
  const page = fixture.nativeElement as HTMLElement;
  const button = (label: string) =>
    Array.from(page.querySelectorAll("button")).find((x) =>
      x.textContent?.trim().startsWith(label),
    )!;
  const click = (label: string) => {
    button(label).click();
    fixture.detectChanges();
  };
  const choose = (index: number, value: string) => {
    const s = page.querySelectorAll("select")[index];
    s.value = value;
    s.dispatchEvent(new Event("change"));
    fixture.detectChanges();
  };
  click("Review");
  return { authUser, page, fixture, post, click, choose, button };
}
const source = { title: "School", start: "2027-01-01 09:00", end: "10:00" };
const comparison = {
  state: "new",
  preview: "verified",
  zone: "Europe/Dublin",
  source,
};
describe("Review private Google entries", () => {
  it("checks a saved happening by ID only on demand and clears on account change", () => {
    const { fixture, page, post, click, authUser } = render();
    fixture.componentRef.setInput("reference", "");
    fixture.componentRef.setInput("connectionID", "");
    fixture.componentRef.setInput("fixedTarget", "h");
    fixture.componentRef.setInput("repeated", false);
    fixture.detectChanges();
    expect(page.classList.contains("ph-no-capture")).toBe(true);
    expect(page.classList.contains("ph-mask")).toBe(true);
    expect(page.hasAttribute("data-private")).toBe(true);
    click("Check for Google");
    expect(page.querySelector("select")).toBeNull();
    expect(post).not.toHaveBeenCalled();
    post.mockReturnValueOnce(
      of({ ...comparison, state: "link", native: source }),
    );
    click("Compare");
    expect(post).toHaveBeenCalledWith(
      "calendar/link",
      expect.objectContaining({
        spaceID: "f",
        target: "h",
        reference: "",
        connectionID: "",
      }),
    );
    expect(page.textContent).toContain("School");
    authUser.next({ uid: "b" });
    fixture.detectChanges();
    expect(page.textContent).not.toContain("School");
  });
  it("offers a second page of targets independently of publication choices", () => {
    const { post, click, page, choose } = render();
    post
      .mockReturnValueOnce(of({ choices: [], more: true }))
      .mockReturnValueOnce(
        of({ choices: [{ title: "Another", id: "h2", start: "Monday" }] }),
      );
    click("Browse all");
    click("Next 100");
    expect(post).toHaveBeenLastCalledWith("calendar/connections", {
      action: "status",
      discover: true,
      spaceID: "f",
      offset: 100,
    });
    expect(page.textContent).toContain("Another");
    choose(1, "h2");
    post.mockReturnValueOnce(of(comparison));
    click("Compare");
    expect(post).toHaveBeenLastCalledWith(
      "calendar/link",
      expect.objectContaining({ target: "h2" }),
    );
  });
  it("offers local management without a Google fetch", () => {
    const { post, fixture, page, click } = render();
    fixture.componentRef.setInput("reference", "");
    fixture.componentRef.setInput("fixedTarget", "h");
    fixture.detectChanges();
    click("Check for Google");
    post.mockReturnValueOnce(
      of({
        state: "link",
        preview: "verified",
        management: true,
        suppressed: true,
      }),
    );
    click("Manage link");
    expect(page.textContent).not.toContain("Apply");
    post.mockReturnValueOnce(of({ saved: true }));
    click("End manual link");
    expect(post).toHaveBeenLastCalledWith(
      "calendar/link",
      expect.objectContaining({
        target: "h",
        action: "unlink",
        management: true,
      }),
    );
  });
  it("shows audience, dates and delivery before creating or importing", () => {
    const { fixture, page, post, click, choose } = render();
    const open = vi.fn();
    fixture.componentInstance.created.subscribe(open);
    expect(page.textContent).toContain("Family");
    expect(page.textContent).toContain("Everyone");
    expect(post).not.toHaveBeenCalled();
    choose(0, "future");
    post.mockReturnValueOnce(
      of({ ...comparison, source: { ...source, through: "2027-03-26" } }),
    );
    click("Compare");
    expect(page.textContent).toContain("Weekly through");
    expect(page.textContent).toContain("Europe/Dublin");
    post.mockReturnValueOnce(of({ saved: true, target: "h" }));
    click("Import once");
    expect(open).toHaveBeenCalledWith("h");
    expect(post.mock.calls.at(-1)?.[1]).toMatchObject({
      action: "import",
      reference: "opaque",
      scope: "future",
      preview: "verified",
    });
  });
  it("requires both field decisions and never writes when declining", () => {
    const { page, post, button, click, choose } = render();
    choose(1, "h");
    post.mockReturnValue(
      of({
        ...comparison,
        native: { ...source, title: "Local" },
        state: "link",
        nativeChanges: ["title"],
        sourceChanges: ["title"],
      }),
    );
    click("Compare");
    expect(page.textContent).toContain("Google changed");
    expect(page.textContent).toContain("Space changed");
    expect(button("Apply").disabled).toBe(true);
    choose(2, "keep");
    choose(3, "source");
    expect(button("Apply").disabled).toBe(false);
    click("Cancel");
    expect(post).toHaveBeenCalledTimes(1);
  });
  it("protects against stale comparisons and uncertain commits", () => {
    const { page, post, click, choose, fixture } = render();
    post.mockReturnValueOnce(of(comparison));
    click("Compare");
    choose(0, "series");
    expect(page.textContent).not.toContain("Import once");
    post
      .mockReturnValueOnce(of(comparison))
      .mockReturnValueOnce(throwError(() => new Error()));
    click("Compare");
    click("Create and link");
    expect(page.textContent).toContain("Could not confirm");
    const late = new Subject<unknown>();
    post.mockReturnValueOnce(late);
    click("Compare");
    fixture.componentRef.setInput("spaceID", "another");
    fixture.detectChanges();
    late.next(comparison);
    fixture.detectChanges();
    expect(page.textContent).not.toContain("School");
  });
});
