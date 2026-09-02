import { ComponentFixture, TestBed } from '@angular/core/testing';
import { describe, beforeEach, it, expect } from 'vitest';
import { ClassName } from '@sneat/ui';
import { HappeningTagsComponent } from './happening-tags.component';
import { happeningTagLimits } from '../../contract-preview/happening-tags-roles';

describe('HappeningTagsComponent', () => {
  let component: HappeningTagsComponent;
  let fixture: ComponentFixture<HappeningTagsComponent>;
  let emitted: (readonly string[])[];

  function type(value: string): void {
    // The component listens to ionInput, whose payload is a CustomEvent.
    fixture.debugElement.componentInstance.onDraftInput(
      new CustomEvent('ionInput', { detail: { value } }),
    );
  }

  function add(): void {
    fixture.debugElement.componentInstance.addTag();
  }

  function error(): string | undefined {
    return fixture.debugElement.componentInstance.$error();
  }

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [HappeningTagsComponent],
      providers: [{ provide: ClassName, useValue: 'HappeningTagsComponent' }],
    }).compileComponents();
    fixture = TestBed.createComponent(HappeningTagsComponent);
    component = fixture.componentInstance;
    emitted = [];
    component.tagsChange.subscribe((tags) => emitted.push(tags));
    fixture.componentRef.setInput('$tags', []);
    fixture.detectChanges();
  });

  it('emits the normalised tag, not what was typed', () => {
    // Otherwise the chip says "Guitar " and the stored value says "guitar",
    // and the user only finds out on reload.
    type('  Guitar  ');
    add();
    expect(emitted).toEqual([['guitar']]);
  });

  it('appends to the existing tags rather than replacing them', () => {
    fixture.componentRef.setInput('$tags', ['guitar']);
    fixture.detectChanges();
    type('piano');
    add();
    expect(emitted).toEqual([['guitar', 'piano']]);
  });

  it('refuses a duplicate out loud instead of silently doing nothing', () => {
    // Normalisation already collapsed the case difference, so the user is
    // looking straight at the chip they just retyped.
    fixture.componentRef.setInput('$tags', ['guitar']);
    fixture.detectChanges();
    type('GUITAR');
    add();
    expect(emitted).toEqual([]);
    expect(error()).toContain('already added');
  });

  it('ignores an empty or whitespace-only entry without complaining', () => {
    type('   ');
    add();
    expect(emitted).toEqual([]);
    expect(error()).toBeUndefined();
  });

  it('refuses a tag longer than the server allows, counting characters', () => {
    // 33 Cyrillic characters are 66 UTF-8 bytes; the limit is runes, so the
    // message must be about characters and must fire at 33, not at 17.
    type('я'.repeat(happeningTagLimits.maxRunes + 1));
    add();
    expect(emitted).toEqual([]);
    expect(error()).toContain('characters');

    type('я'.repeat(happeningTagLimits.maxRunes));
    add();
    expect(emitted.length).toBe(1);
  });

  it('refuses a tag containing a newline', () => {
    // A newline turns one tag into two in every rendering of it.
    type('guitar\npiano');
    add();
    expect(emitted).toEqual([]);
    expect(error()).toContain('control characters');
  });

  it('stops at the maximum number of tags', () => {
    const full = Array.from(
      { length: happeningTagLimits.maxCount },
      (_, i) => `tag${i}`,
    );
    fixture.componentRef.setInput('$tags', full);
    fixture.detectChanges();
    type('onemore');
    add();
    expect(emitted).toEqual([]);
    expect(error()).toContain(`${happeningTagLimits.maxCount}`);
  });

  it('removes exactly the tag asked for', () => {
    fixture.componentRef.setInput('$tags', ['guitar', 'piano']);
    fixture.detectChanges();
    fixture.debugElement.componentInstance.removeTag('guitar');
    expect(emitted).toEqual([['piano']]);
  });

  it('clears a stale error as soon as the user starts fixing it', () => {
    type('guitar\npiano');
    add();
    expect(error()).toBeDefined();
    type('guitar');
    expect(error()).toBeUndefined();
  });

  it('renders no tag row for a happening with no tags', () => {
    // AC:tags-are-editable-in-the-ui — "a happening with no tags shows no empty
    // tag row".
    fixture.componentRef.setInput('$tags', []);
    fixture.componentRef.setInput('$readonly', true);
    fixture.detectChanges();
    expect((fixture.nativeElement as HTMLElement).textContent?.trim()).toBe('');
  });
});
