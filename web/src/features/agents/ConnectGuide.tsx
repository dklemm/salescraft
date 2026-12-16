// "Connect an agent" (docs/proposals/agents.md §3.8, docs/SPEC.md R-5.1.23): the workspace's MCP URL
// with a copy button, the command that adds it to an MCP client that speaks remote servers (it signs in
// over OAuth, and an owner or admin approves it on the consent page), and a REST call with an API token.
// Every snippet is made from the page's own origin, so it names the real host.
import { useTranslation } from 'react-i18next';

import { Button } from '../../ui/base';
import { Dialog, DialogClose } from '../../ui/overlay';
import { CopyField } from '../integrations/CopyField';
import { connectSnippets } from './api';
import styles from './Agents.module.css';

export function ConnectGuide({
  open,
  onOpenChange,
  origin = window.location.origin,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  origin?: string;
}) {
  const { t } = useTranslation('agents');
  const snippets = connectSnippets(origin);
  return (
    <Dialog
      open={open}
      onOpenChange={onOpenChange}
      size="lg"
      title={t('connect.title')}
      description={t('connect.description')}
      footer={
        <DialogClose>
          <Button variant="primary">{t('connect.done')}</Button>
        </DialogClose>
      }
    >
      <div className={styles['guide']}>
        <section aria-labelledby="connect-mcp" className={styles['guideStep']}>
          <h3 id="connect-mcp" className={styles['subheading']}>
            {t('connect.mcp.title')}
          </h3>
          <p className={styles['muted']}>{t('connect.mcp.text')}</p>
          <CopyField
            label={t('connect.mcp.url')}
            copyLabel={t('connect.mcp.copyUrl')}
            value={snippets.mcpUrl}
          />
          <CopyField
            multiline
            label={t('connect.mcp.command')}
            copyLabel={t('connect.mcp.copyCommand')}
            value={snippets.mcpCommand}
          />
          <p className={styles['muted']}>{t('connect.mcp.consent')}</p>
        </section>
        <section aria-labelledby="connect-rest" className={styles['guideStep']}>
          <h3 id="connect-rest" className={styles['subheading']}>
            {t('connect.rest.title')}
          </h3>
          <p className={styles['muted']}>{t('connect.rest.text')}</p>
          <CopyField
            multiline
            label={t('connect.rest.example')}
            copyLabel={t('connect.rest.copyExample')}
            value={snippets.curl}
          />
        </section>
      </div>
    </Dialog>
  );
}
