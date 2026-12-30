import { getRelatedItemIDs, IRelatedModules } from '@sneat/dto';
import { CalendarDaySlot } from '../services/calendar-types';
import { ICalendarFilter } from './calendar/components/calendar-filter/calendar-filter';

export function hasContact(
  spaceID: string,
  contactIDs: readonly string[],
  related?: IRelatedModules,
): boolean {
  if (!contactIDs.length) {
    return true;
  }
  const relatedContactIDs = getRelatedItemIDs(
    related,
    'contactus',
    'contacts',
    spaceID,
  );
  return (
    (!relatedContactIDs?.length && contactIDs.includes('')) ||
    relatedContactIDs?.some((id) => contactIDs.includes(id))
  );
}

function documentContactIDs(spaceID: string, related?: IRelatedModules): readonly string[] {
  const ids = new Set<string>();
  for (const [key, relationship] of Object.entries(related?.['contactus']?.['contacts'] ?? {})) {
    if (!relationship || (!("associated" in relationship && relationship.associated === true) &&
      !Object.keys(relationship.rolesOfItem ?? {}).length && !Object.keys(relationship.rolesToItem ?? {}).length)) {
      continue;
    }
    const separator = key.indexOf('@');
    const id = separator === -1 ? key : key.slice(0, separator);
    if (id && (separator === -1 || key.slice(separator + 1) === spaceID)) {
      ids.add(id);
    }
  }
  return [...ids];
}

// noinspection JSMethodCanBeStatic

// export function hasWeekday(slots: IHappeningSlot[] | undefined, weekdays?: WeekdayCode2[]): boolean {
// 	return !weekdays || !!slots?.some(slot => slot.weekdays?.some(wd => weekdays.includes(wd)));
// }

export function isSlotVisible(
  slot: CalendarDaySlot,
  filter: ICalendarFilter,
): boolean {
  const single = slot.singleSummary || (slot.happening.dbo?.type ?? slot.happening.brief?.type) === 'single';
  if (single && !filter.showSingles) {
    return false;
  }
  if (single) {
    const ids = slot.singleSummary
      ? slot.singleSummary.contactIDs
      : documentContactIDs(slot.happening.space.id, (slot.happening.dbo ?? slot.happening.brief)?.related);
    const matchesContacts = !filter.contactIDs.length || !!ids && (
      (!ids.length && filter.contactIDs.includes('')) ||
      ids.some((id) => filter.contactIDs.includes(id) || filter.contactIDs.includes(id + '@' + slot.happening.space.id))
    );
    return matchesContacts && slot.title.toLowerCase().includes(filter.text) &&
      (!filter.repeats?.length || filter.repeats.includes(slot.repeats));
  }
  if (
    !hasContact(
      slot.happening.space.id,
      filter.contactIDs,
      slot.happening?.dbo?.related || slot.happening?.brief?.related,
    )
  ) {
    return false;
  }
  // if (!hasWeekday(happening?.brief?.slots || happening?.dto?.slots, weekdays)) {
  // 	return false;
  // }
  const happeningBrief = slot.happening?.brief || slot.happening?.dbo;
  if (
    filter.repeats?.length &&
    !Object.values(happeningBrief?.slots || {}).some((slot) =>
      filter.repeats.includes(slot.repeats),
    )
  ) {
    return false;
  }

  return (
    ((!!slot.happening && filter.showRecurrings) ||
      (!!slot.happening && filter.showSingles)) &&
    (!filter || slot.title.toLowerCase().includes(filter.text))
  );
}
