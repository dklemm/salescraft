// The settings pages (docs/SPEC.md R-5.1.8): /settings opens the first section.
import { Navigate, type RouteDef } from '../../app/router';
import { ActivityTypes } from './ActivityTypes';
import { BusinessLines } from './BusinessLines';
import { CustomFields } from './CustomFields';
import { LostReasons } from './LostReasons';
import { Pipelines } from './Pipelines';
import { Products } from './Products';
import { SettingsPage } from './Settings';

export const routes: readonly RouteDef[] = [
  { path: '/settings', page: () => <Navigate to="/settings/lines" /> },
  { path: '/settings/lines', page: ({ me }) => <SettingsPage me={me}>{<BusinessLines />}</SettingsPage> },
  { path: '/settings/pipelines', page: ({ me }) => <SettingsPage me={me}>{<Pipelines />}</SettingsPage> },
  { path: '/settings/products', page: ({ me }) => <SettingsPage me={me}>{<Products />}</SettingsPage> },
  { path: '/settings/fields', page: ({ me }) => <SettingsPage me={me}>{<CustomFields />}</SettingsPage> },
  {
    path: '/settings/activity-types',
    page: ({ me }) => <SettingsPage me={me}>{<ActivityTypes />}</SettingsPage>,
  },
  {
    path: '/settings/lost-reasons',
    page: ({ me }) => <SettingsPage me={me}>{<LostReasons />}</SettingsPage>,
  },
];
