import {
  Component,
  inject,
  OnInit,
  ViewChild,
  signal,
  ChangeDetectionStrategy,
  input
} from '@angular/core';
import {
  FormControl,
  FormGroup,
  ReactiveFormsModule,
  Validators,
} from '@angular/forms';
import {
  IonButton,
  IonButtons,
  IonContent,
  IonFooter,
  IonHeader,
  IonIcon,
  IonInput,
  IonItem,
  IonLabel,
  IonSpinner,
  IonTextarea,
  IonTitle,
  IonToolbar,
} from '@ionic/angular';
import {
  HappeningService,
  HappeningServiceModule,
  IUpdateHappeningTextsRequest,
} from '../../services/happening.service';
import { IHappeningContext } from '@sneat/extension-calendarius-contract';
import { ClassName, SneatBaseModalComponent } from '@sneat/ui';

@Component({
  imports: [
    IonButton,
    IonButtons,
    IonIcon,
    IonInput,
    IonItem,
    IonLabel,
    ReactiveFormsModule,
    IonHeader,
    IonToolbar,
    IonTitle,
    IonContent,
    IonFooter,
    IonTextarea,
    HappeningServiceModule,
    IonSpinner,
  ],
  providers: [{ provide: ClassName, useValue: 'HappeningTitleModalComponent' }],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: './happening-title-modal.component.html',
  selector: 'sneat-happening-title-modal',
})
export class HappeningTitleModalComponent
  extends SneatBaseModalComponent
  implements OnInit
{
  readonly happening = input.required<IHappeningContext | undefined>();

  @ViewChild('titleInput', { static: true }) titleInput?: IonInput;

  protected readonly title = new FormControl<string>('', Validators.required);
  protected readonly summary = new FormControl<string>('');
  protected readonly description = new FormControl<string>('');

  protected readonly form = new FormGroup({
    title: this.title,
  });

  // eslint-disable-next-line @typescript-eslint/no-empty-function
  protected onEnter(_event?: Event): void {}

  private happeningService = inject(HappeningService);

  public constructor() {
    super();
  }

  ngOnInit(): void {
    const h = this.happening() || { id: '', space: { id: '' } };
    this.title.setValue(h?.dbo?.title || h?.brief?.title || h.id);
    // SF-A: preload the texts this modal EDITS. Without this the boxes opened
    // blank on a lesson that had both, so a user who did not retype them was
    // silently proposing to change them -- and with `*string` on the server
    // (where absent now means "leave alone") the pair below made clearing them
    // impossible instead. The two halves must ship together: preloading alone
    // would leave clearing broken, and sending "" alone would make every title
    // edit wipe both.
    this.summary.setValue(h?.dbo?.summary || '');
    this.description.setValue(h?.dbo?.description || '');
  }

  protected readonly $isSubmitting = signal(false);

  protected submit(): void {
    const happening = this.happening();
    const spaceID = happening?.space?.id;
    const happeningID = happening?.id;
    if (!spaceID) {
      throw new Error('space ID is not defined');
    }
    if (!happeningID) {
      throw new Error('happening ID is not defined');
    }
    const title = this.title.value;
    if (!title) {
      return;
    }
    const request: IUpdateHappeningTextsRequest = {
      spaceID,
      happeningID,
      title,
      // `?? ''`, never `|| undefined`: an emptied box must send "" so the
      // server CLEARS the field. `undefined` is dropped by JSON.stringify, and
      // an absent key now means "leave it exactly as it is" -- which made this,
      // the only editor of a summary or description in the whole UI, unable to
      // clear either one.
      summary: this.summary.value ?? '',
      description: this.description.value ?? '',
    };
    this.$isSubmitting.set(true);
    this.happeningService.updateHappeningTexts(request).subscribe({
      next: () => {
        this.$isSubmitting.set(false);
        this.dismissModal();
      },
      error: (error) => {
        this.$isSubmitting.set(false);
        this.errorLogger.logError(error, 'Failed to update happening texts');
      },
    });
  }
}
