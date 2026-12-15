// An open activity as the timeline (R-5.1.11) and Today (R-5.1.15) show it: the box that marks it done
// and its meta line. One component, so both screens show and announce an activity alike.
import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { useLocale } from '../../i18n/useLocale';
import { Badge, Checkbox } from '../../ui/base';
import { useTypeName } from '../records/activityTypes';
import type { Activity } from './api';
import { formatDue } from './labels';

/**
 * Marks the activity done: ticking it calls onComplete (which opens "Schedule the next one?"). Its
 * label names the activity for screen readers; the class given can hide it where the subject shows.
 */
export function MarkDone({
  activity,
  onComplete,
  disabled = false,
  className,
}: {
  activity: Activity;
  onComplete: (a: Activity) => void;
  disabled?: boolean;
  className?: string | undefined;
}) {
  const { t } = useTranslation('common');
  return (
    <Checkbox
      label={t('timeline.activity.markDone', { subject: activity.subject })}
      className={className}
      checked={false}
      disabled={disabled}
      onCheckedChange={(checked) => {
        if (checked === true) onComplete(activity);
      }}
    />
  );
}

/** The activity's type and when it is due, with a badge when it is overdue or due today; then children. */
export function OpenActivityMeta({
  activity,
  className,
  children,
}: {
  activity: Activity;
  className?: string | undefined;
  children?: ReactNode;
}) {
  const { t } = useTranslation('common');
  const { locale } = useLocale();
  const typeName = useTypeName();
  return (
    <p className={className}>
      {typeName(activity.type)} · {formatDue(locale, activity)}
      {activity.due === 'overdue' ? (
        <>
          {' '}
          <Badge tone="danger">{t('timeline.due.overdue')}</Badge>
        </>
      ) : activity.due === 'today' ? (
        <>
          {' '}
          <Badge tone="warning">{t('timeline.due.today')}</Badge>
        </>
      ) : null}
      {children}
    </p>
  );
}
