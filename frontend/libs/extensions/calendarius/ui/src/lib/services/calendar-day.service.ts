import { Injectable, NgModule, inject, Injector } from "@angular/core";
import { Firestore as AngularFirestore } from "firebase/firestore";
import { SneatApiService } from "@sneat/api";
import {
  ICalendarDayBrief,
  ICalendarDayDbo,
} from "@sneat/extension-calendarius-contract";
import { ErrorLogger, IErrorLogger } from "@sneat/core";
import { ISpaceContext } from "@sneat/space-models";
import { ModuleSpaceItemService } from "@sneat/space-services";

@Injectable()
export class CalendarDayService {
  private readonly errorLogger = inject<IErrorLogger>(ErrorLogger);
  readonly afs = inject(AngularFirestore);

  private readonly spaceItemService: ModuleSpaceItemService<
    ICalendarDayBrief,
    ICalendarDayDbo
  >;

  constructor() {
    const afs = this.afs;
    const sneatApiService = inject(SneatApiService);
    const injector = inject(Injector);
    this.spaceItemService = new ModuleSpaceItemService(
      injector,
      "calendarius",
      "days",
      afs,
      sneatApiService,
    );
  }

  // The day record holds reservation holder and resource refs (visible to
  // Space members, not for logs), so snapshots are not logged.
  public watchSpaceDay(space: ISpaceContext, dateID: string) {
    return this.spaceItemService.watchSpaceItemByIdWithSpaceRef(space, dateID);
  }
}

@NgModule({ providers: [CalendarDayService] })
export class CalendarDayServiceModule {} // TODO: Should we simply pass to `provide: []`?
