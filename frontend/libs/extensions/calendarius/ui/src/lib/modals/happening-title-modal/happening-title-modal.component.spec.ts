import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ModalController } from '@ionic/angular';
import { of } from 'rxjs';
import { ErrorLogger } from '@sneat/core';
import { ClassName } from '@sneat/ui';
import { HappeningService } from '../../services/happening.service';
import { HappeningTitleModalComponent } from './happening-title-modal.component';

describe('HappeningTitleModalComponent', () => {
  let component: HappeningTitleModalComponent;
  let fixture: ComponentFixture<HappeningTitleModalComponent>;
  let updateHappeningTexts: ReturnType<typeof vi.fn>;

  beforeEach(async () => {
    updateHappeningTexts = vi.fn(() => of(undefined));
    await TestBed.configureTestingModule({
      imports: [HappeningTitleModalComponent],
      providers: [
        { provide: ClassName, useValue: 'HappeningTitleModalComponent' },
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        {
          provide: ModalController,
          // dismiss must return a PROMISE: SneatBaseModalComponent.dismissModal
          // chains .catch() onto it, so a bare vi.fn() returning undefined
          // throws an uncaught TypeError after a successful submit. All tests
          // still "passed" while vitest failed the run on the unhandled error.
          useValue: { dismiss: vi.fn(() => Promise.resolve(true)) },
        },
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(HappeningTitleModalComponent, {
        set: {
          imports: [],
          schemas: [CUSTOM_ELEMENTS_SCHEMA],
          template: '',
          providers: [
            { provide: ClassName, useValue: 'HappeningTitleModalComponent' },
            {
              provide: HappeningService,
              useValue: { updateHappeningTexts },
            },
          ],
        },
      })
      .compileComponents();
    fixture = TestBed.createComponent(HappeningTitleModalComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('happening', {
      id: 'test-happening',
      space: { id: 'test-space' },
    });
    // Zoneless: drain the async work the component scheduled during
    // construction/first CD, which zone.js used to flush for us.
    await fixture.whenStable();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  // ─── SF-A ───
  //
  // This modal is the ONLY editor of a happening's summary and description
  // anywhere in the calendarius UI (the form renders both readonly). Two bugs
  // met here once the server made those fields `*string`:
  //
  //   1. ngOnInit populated only the title, so the boxes opened BLANK on a
  //      lesson that had both;
  //   2. submit sent `this.summary.value || undefined`, and an absent key now
  //      means "leave it exactly as it is".
  //
  // Together: the texts were invisible in their own editor, and there was no
  // path in the product to clear either one. Both halves are pinned here,
  // because fixing either alone makes things worse rather than better.
  describe('summary and description round-trip', () => {
    function openWith(happening: Record<string, unknown>): void {
      fixture = TestBed.createComponent(HappeningTitleModalComponent);
      component = fixture.componentInstance;
      fixture.componentRef.setInput('happening', happening);
      fixture.detectChanges();
    }

    function controls(): {
      summary: { value: string | null; setValue(v: string): void };
      description: { value: string | null; setValue(v: string): void };
    } {
      return component as unknown as {
        summary: { value: string | null; setValue(v: string): void };
        description: { value: string | null; setValue(v: string): void };
      };
    }

    function submit(): Record<string, unknown> {
      (component as unknown as { submit(): void }).submit();
      expect(updateHappeningTexts).toHaveBeenCalled();
      return updateHappeningTexts.mock.calls[0][0];
    }

    it('PRELOADS the stored summary and description', () => {
      openWith({
        id: 'h1',
        space: { id: 's1' },
        dbo: {
          title: 'Thursday guitar',
          summary: 'Weekly guitar lesson',
          description: 'Bring your own guitar. Parents welcome.',
        },
      });

      expect(controls().summary.value).toBe('Weekly guitar lesson');
      expect(controls().description.value).toBe(
        'Bring your own guitar. Parents welcome.',
      );
    });

    it('CLEARS them when the user empties the boxes', () => {
      openWith({
        id: 'h1',
        space: { id: 's1' },
        dbo: {
          title: 'Thursday guitar',
          summary: 'Weekly guitar lesson',
          description: 'Bring your own guitar.',
        },
      });

      controls().summary.setValue('');
      controls().description.setValue('');
      const request = submit();

      // "" and not undefined: JSON.stringify drops undefined, and the server
      // reads an absent key as "leave alone". An explicitly empty string is the
      // only way to say "clear it".
      expect(request['summary']).toBe('');
      expect(request['description']).toBe('');
      expect(JSON.stringify(request)).toContain('"summary":""');
      expect(JSON.stringify(request)).toContain('"description":""');
    });

    it('sends edited values unchanged', () => {
      openWith({
        id: 'h1',
        space: { id: 's1' },
        dbo: { title: 'Thursday guitar', summary: 'Old', description: 'Old d' },
      });

      controls().summary.setValue('New summary');
      controls().description.setValue('New description');
      const request = submit();

      expect(request['summary']).toBe('New summary');
      expect(request['description']).toBe('New description');
      expect(request['title']).toBe('Thursday guitar');
    });

    it('a happening with no texts still submits a clean pair', () => {
      openWith({ id: 'h1', space: { id: 's1' }, dbo: { title: 'Untitled' } });

      expect(controls().summary.value).toBe('');
      const request = submit();
      expect(request['summary']).toBe('');
      expect(request['description']).toBe('');
    });
  });
});
