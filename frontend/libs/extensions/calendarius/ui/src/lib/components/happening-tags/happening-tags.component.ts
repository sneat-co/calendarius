import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
  signal,
} from '@angular/core';
import {
  IonButton,
  IonChip,
  IonIcon,
  IonInput,
  IonItem,
  IonLabel,
  IonNote,
} from '@ionic/angular';
import { ClassName } from '@sneat/ui';
// TODO: import from '@sneat/extension-calendarius-contract' once the pin moves
//  to >= 0.28.0 — see lib/contract-preview/happening-tags-roles.ts.
import {
  happeningTagError,
  happeningTagLimits,
  normalizeHappeningTags,
} from '../../contract-preview/happening-tags-roles';

/**
 * The tags input: a text box that turns what you type into removable chips.
 *
 * PURELY PRESENTATIONAL — it never calls the API. It emits the new list and the
 * parent decides what that means: the create form folds it into the
 * `create_happening` payload, the happening page persists it through
 * `HappeningService.updateHappeningTags`. That split is what lets the same
 * component serve a happening that does not exist yet and one that does.
 *
 * Built from `ion-chip` + `ion-input` rather than a shared widget because the
 * fleet has NO chips/tags component: `@sneat/components` has country, date,
 * card-list, filter-item and virtual-slider; `@sneat/ui` has `select-from-list`
 * and `multi-selector`, both of which pick from a KNOWN list, and tags are
 * free text. Searching every frontend in sneat-co for `ion-chip` returns
 * nothing at all. So this is the simplest honest input rather than a rejected
 * reuse — and it is deliberately kept free of calendarius specifics below the
 * inputs, so it can move to `@sneat/components` the moment a second module
 * wants tags.
 */
// Instance counter for the aria-describedby id below. Module-scoped rather than
// random so the ids are stable and readable in a DOM dump.
let nextTagsComponentID = 0;

@Component({
  imports: [IonChip, IonIcon, IonInput, IonItem, IonLabel, IonNote, IonButton],
  providers: [{ provide: ClassName, useValue: 'HappeningTagsComponent' }],
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'sneat-happening-tags',
  templateUrl: 'happening-tags.component.html',
})
export class HappeningTagsComponent {
  public readonly $tags = input<readonly string[]>([]);

  /** Hides the input and the remove buttons — the card/detail read-only view. */
  public readonly $readonly = input(false);

  /** Greys out the editor while a save is in flight. */
  public readonly $disabled = input(false);

  public readonly tagsChange = output<readonly string[]>();

  protected readonly $draft = signal('');

  protected readonly $error = signal<string | undefined>(undefined);

  protected readonly maxCount = happeningTagLimits.maxCount;

  /**
   * A stable id for the note under the input, so `aria-describedby` can point at
   * it. Unique per instance because a happening page renders this component
   * more than once (the form's editor and the card's read-only view), and two
   * elements sharing an id make `aria-describedby` resolve to whichever the
   * browser saw first.
   */
  protected readonly noteId = `happening-tags-note-${nextTagsComponentID++}`;

  /** null when there is no note, so the attribute is omitted rather than dangling. */
  protected readonly $noteId = computed(() =>
    this.$error() || this.$isFull() ? this.noteId : null,
  );

  protected readonly $isFull = computed(
    () => this.$tags().length >= happeningTagLimits.maxCount,
  );

  protected onDraftInput(event: Event): void {
    const value = (event as CustomEvent<{ value?: string | null }>).detail
      ?.value;
    this.$draft.set(value || '');
    // Clear a stale complaint as soon as the user starts fixing it, rather than
    // leaving red text under a box that no longer contains the bad value.
    if (this.$error()) {
      this.$error.set(undefined);
    }
  }

  protected addTag(): void {
    const [tag] = normalizeHappeningTags([this.$draft()]);
    if (!tag) {
      // Nothing typed, or only whitespace: not an error worth shouting about.
      this.$draft.set('');
      return;
    }
    const error = happeningTagError(tag);
    if (error) {
      this.$error.set(error);
      return;
    }
    const tags = this.$tags();
    if (tags.includes(tag)) {
      // Normalisation already collapsed the case difference, so the user is
      // looking straight at the chip they just retyped. Say so, do not silently
      // no-op.
      this.$error.set(`"${tag}" is already added`);
      return;
    }
    if (tags.length >= happeningTagLimits.maxCount) {
      this.$error.set(
        `at most ${happeningTagLimits.maxCount} tags are allowed`,
      );
      return;
    }
    this.$error.set(undefined);
    this.$draft.set('');
    this.tagsChange.emit([...tags, tag]);
  }

  protected removeTag(tag: string): void {
    this.$error.set(undefined);
    this.tagsChange.emit(this.$tags().filter((t) => t !== tag));
  }
}
