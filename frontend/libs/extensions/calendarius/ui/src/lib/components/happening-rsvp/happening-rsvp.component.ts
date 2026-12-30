import { HttpErrorResponse } from "@angular/common/http";
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  inject,
  input,
  signal,
  viewChild,
} from "@angular/core";
import { takeUntilDestroyed } from "@angular/core/rxjs-interop";
import { IonButton } from "@ionic/angular";
import { IHappeningContext } from "@sneat/extension-calendarius-contract";
import { HappeningService } from "../../services/happening.service";

interface RsvpLookup {
  readonly spaceID: string;
  readonly happeningID: string;
  readonly status: "checking" | "unlinked" | "linked" | "failed";
  readonly url?: string;
}

@Component({
  selector: "sneat-happening-rsvp",
  imports: [IonButton],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (canCheck()) {
      @if (currentLookup()?.url; as url) {
        <a #result class="manage-link" [href]="url" target="_blank" rel="noopener noreferrer">
          Manage RSVPs
        </a>
      } @else if (currentLookup()?.status === "unlinked") {
        <p #result role="status" tabindex="-1">RSVP setup is unavailable for this calendar event.</p>
      } @else {
        <ion-button
          fill="clear"
          [disabled]="currentLookup()?.status === 'checking'"
          (click)="showOptions()"
        >
          {{
            currentLookup()?.status === "checking"
              ? "Checking RSVP options"
              : "Set up RSVPs"
          }}
        </ion-button>
      }
      @if (currentLookup()?.status === "failed") {
        <p #result role="alert" tabindex="-1">Could not check RSVP options. Try again.</p>
      }
    }
  `,
  styles: `
    :host {
      display: block;
      padding: 0 1rem;
    }
    .manage-link {
      display: inline-flex;
      align-items: center;
      min-height: 44px;
      padding: 0 .75rem;
      border: 1px solid currentColor;
      border-radius: .5rem;
    }
  `,
})
export class HappeningRsvpComponent {
  readonly happening = input.required<IHappeningContext>();
  private readonly happeningService = inject(HappeningService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly injector = inject(Injector);
  private readonly result = viewChild<ElementRef<HTMLElement>>("result");
  private readonly lookup = signal<RsvpLookup | undefined>(undefined);

  protected readonly currentLookup = computed(() => {
    const happening = this.happening();
    const lookup = this.lookup();
    return lookup?.spaceID === happening.space?.id &&
      lookup?.happeningID === happening.id
      ? lookup
      : undefined;
  });

  protected readonly canCheck = computed(() => {
    const happening = this.happening();
    return (
      !!(happening.id && happening.space?.id && happening.space.type) &&
      (happening.dbo?.kind ?? happening.brief?.kind) === "event"
    );
  });

  protected showOptions(): void {
    if (!this.canCheck() || this.currentLookup()?.status === "checking") {
      return;
    }
    const { id: happeningID, space } = this.happening();
    if (!space) {
      return;
    }
    const checking: RsvpLookup = {
      spaceID: space.id,
      happeningID,
      status: "checking",
    };
    this.lookup.set(checking);
    // The Eventius read checks the caller's membership and exact event key.
    // This first step never creates a link or a separate occasion.
    this.happeningService
      .getRsvpEvent(space.id, happeningID)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (event) => {
          if (this.currentLookup() !== checking) {
            return;
          }
          if (event.id !== happeningID || event.spaceID !== space.id) {
            this.showResult({ ...checking, status: "unlinked" });
            return;
          }
          const type = encodeURIComponent(space.type ?? "");
          const id = encodeURIComponent(space.id);
          const eventID = encodeURIComponent(happeningID);
          this.showResult({
            ...checking,
            status: "linked",
            url: `https://rsvp.express/space/${type}/${id}/events/${eventID}`,
          });
        },
        error: (error: unknown) => {
          if (this.currentLookup() === checking) {
            this.showResult({
              ...checking,
              status:
                error instanceof HttpErrorResponse && error.status === 404
                  ? "unlinked"
                  : "failed",
            });
          }
        },
      });
  }
  private showResult(result: RsvpLookup): void {
    this.lookup.set(result);
    afterNextRender(() => {
      if (this.currentLookup() === result) {
        this.result()?.nativeElement.focus();
      }
    }, { injector: this.injector });
  }

}
