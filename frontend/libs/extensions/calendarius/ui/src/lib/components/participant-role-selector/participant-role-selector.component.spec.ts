import { happeningParticipantRoleTitle } from '../../happening-roles';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { describe, beforeEach, it, expect } from 'vitest';
import { ClassName } from '@sneat/ui';
import { ParticipantRoleSelectorComponent } from './participant-role-selector.component';
import {
  HappeningParticipantRole,
  happeningParticipantRoles,
} from '@sneat/extension-calendarius-contract';

describe('ParticipantRoleSelectorComponent', () => {
  let component: ParticipantRoleSelectorComponent;
  let fixture: ComponentFixture<ParticipantRoleSelectorComponent>;
  let emitted: string[];

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [ParticipantRoleSelectorComponent],
      providers: [
        { provide: ClassName, useValue: 'ParticipantRoleSelectorComponent' },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(ParticipantRoleSelectorComponent);
    component = fixture.componentInstance;
    emitted = [];
    component.roleChange.subscribe((role) => emitted.push(role));
    fixture.detectChanges();
  });

  it('defaults to participant — the value the server assumes', () => {
    expect(component.$role()).toBe('participant');
  });

  it('renders one option per role, so a new server-side role needs no edit here', () => {
    const options = fixture.nativeElement.querySelectorAll(
      'ion-select-option',
    ) as NodeListOf<HTMLElement>;
    expect(options.length).toBe(happeningParticipantRoles.length);
  });

  it('labels every role for a human while the wire value stays lower-case', () => {
    const options = [
      ...(fixture.nativeElement.querySelectorAll(
        'ion-select-option',
      ) as NodeListOf<HTMLElement & { value: HappeningParticipantRole }>),
    ];
    // The wire values are exactly the contract's lower-case roles.
    expect(options.map((o) => o.value)).toEqual([...happeningParticipantRoles]);
    // Each option shows that role's label, capitalised for a human.
    options.forEach((o) => {
      const text = o.textContent?.trim() || '';
      expect(text).toBe(happeningParticipantRoleTitle(o.value));
      expect(text).not.toEqual(text.toLowerCase());
    });
  });

  it('emits the selected role', () => {
    fixture.debugElement.componentInstance.onRoleChange(
      new CustomEvent('ionChange', { detail: { value: 'teacher' } }),
    );
    expect(emitted).toEqual(['teacher']);
  });

  it('emits nothing when the select reports no value', () => {
    // ion-select fires ionChange with a null value while it is being reset;
    // forwarding that would clear the role behind the user's back.
    fixture.debugElement.componentInstance.onRoleChange(
      new CustomEvent('ionChange', { detail: { value: null } }),
    );
    expect(emitted).toEqual([]);
  });
});
