import { ComponentFixture, TestBed } from '@angular/core/testing';
import { describe, beforeEach, it, expect } from 'vitest';
import { IHappeningContext } from '@sneat/extension-calendarius-contract';
import { ClassName } from '@sneat/ui';
import { HappeningRoleBadgesComponent } from './happening-role-badges.component';

const created = { created: { by: 'u1', at: '2026-09-02T00:00:00Z' } };

function happeningWithRoles(
  roles: Record<string, Record<string, typeof created>>,
): IHappeningContext {
  const contacts = Object.fromEntries(
    Object.entries(roles).map(([id, rolesOfItem]) => [id, { rolesOfItem }]),
  );
  return {
    id: 'h1',
    space: { id: 'space1' },
    brief: { related: { contactus: { contacts } } },
  } as unknown as IHappeningContext;
}

describe('HappeningRoleBadgesComponent', () => {
  let fixture: ComponentFixture<HappeningRoleBadgesComponent>;

  function text(): string {
    return (fixture.nativeElement as HTMLElement).textContent?.trim() || '';
  }

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [HappeningRoleBadgesComponent],
      providers: [
        { provide: ClassName, useValue: 'HappeningRoleBadgesComponent' },
      ],
    }).compileComponents();
    fixture = TestBed.createComponent(HappeningRoleBadgesComponent);
  });

  it('renders the teacher badge with the contact name', () => {
    fixture.componentRef.setInput(
      '$happening',
      happeningWithRoles({ alice: { teacher: created } }),
    );
    fixture.componentRef.setInput('$contacts', [
      { id: 'alice', brief: { title: 'Alice Smith' } },
    ]);
    fixture.detectChanges();
    expect(text()).toContain('Teacher: Alice Smith');
  });

  it('renders NOTHING when nobody holds a role other than participant', () => {
    // A calendar of ordinary happenings must look exactly as it did before
    // roles existed — the badge is a signal, not furniture.
    fixture.componentRef.setInput(
      '$happening',
      happeningWithRoles({ alice: { participant: created }, bob: {} }),
    );
    fixture.componentRef.setInput('$contacts', [
      { id: 'alice', brief: { title: 'Alice Smith' } },
    ]);
    fixture.detectChanges();
    expect(text()).toBe('');
  });

  it('falls back to the contact ID rather than dropping the badge', () => {
    // A visible teacher with an ugly label beats a teacher who silently
    // disappears from the card because the contacts had not loaded yet.
    fixture.componentRef.setInput(
      '$happening',
      happeningWithRoles({ alice: { teacher: created } }),
    );
    fixture.componentRef.setInput('$contacts', undefined);
    fixture.detectChanges();
    expect(text()).toContain('Teacher: alice');
  });

  it('joins several holders of one role into a single badge', () => {
    fixture.componentRef.setInput(
      '$happening',
      happeningWithRoles({
        alice: { teacher: created },
        carol: { teacher: created },
      }),
    );
    fixture.componentRef.setInput('$contacts', [
      { id: 'alice', brief: { title: 'Alice' } },
      { id: 'carol', brief: { title: 'Carol' } },
    ]);
    fixture.detectChanges();
    expect(text()).toContain('Teacher: Alice, Carol');
  });

  it('renders one badge per named role, in vocabulary order', () => {
    fixture.componentRef.setInput(
      '$happening',
      happeningWithRoles({
        alice: { assistant: created },
        bob: { teacher: created },
      }),
    );
    fixture.componentRef.setInput('$contacts', [
      { id: 'alice', brief: { title: 'Alice' } },
      { id: 'bob', brief: { title: 'Bob' } },
    ]);
    fixture.detectChanges();
    const badges = [
      ...((fixture.nativeElement as HTMLElement).querySelectorAll(
        'ion-badge',
      ) as NodeListOf<HTMLElement>),
    ].map((b) => b.textContent?.trim());
    expect(badges).toEqual(['Teacher: Bob', 'Assistant: Alice']);
  });

  it('renders nothing for a happening that is not loaded yet', () => {
    fixture.componentRef.setInput('$happening', undefined);
    fixture.detectChanges();
    expect(text()).toBe('');
  });
});
