import { HttpErrorResponse } from "@angular/common/http";
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  inject,
  input,
  signal,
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
        <ion-button
          fill="outline"
          [href]="url"
          target="_blank"
          rel="noopener noreferrer"
          >Manage RSVPs</ion-button
        >
      } @else if (currentLookup()?.status === "unlinked") {
        <p role="status">RSVP setup is unavailable for this calendar event.</p>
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
        <p role="alert">Could not check RSVP options. Try again.</p>
      }
    }
  `,
  styles: `
    :host {
      display: block;
      padding: 0 1rem;
    }
  `,
})
export class HappeningRsvpComponent {
  readonly happening = input.required<IHappeningContext>();
  private readonly happeningService = inject(HappeningService);
  private readonly destroyRef = inject(DestroyRef);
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
          if (this.lookup() !== checking) {
            return;
          }
          if (event.id !== happeningID || event.spaceID !== space.id) {
            this.lookup.set({ ...checking, status: "unlinked" });
            return;
          }
          const type = encodeURIComponent(space.type ?? "");
          const id = encodeURIComponent(space.id);
          const eventID = encodeURIComponent(happeningID);
          this.lookup.set({
            ...checking,
            status: "linked",
            url: `https://rsvp.express/space/${type}/${id}/events/${eventID}`,
          });
        },
        error: (error: unknown) => {
          if (this.lookup() === checking) {
            this.lookup.set({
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
}
