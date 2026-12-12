import { Fragment, useState } from 'react';
import { Anchor, Badge, Divider, Group, List, Modal, ScrollArea, Stack, Text, Title, UnstyledButton } from '@mantine/core';
import { IconBrandGithub, IconNews } from '@tabler/icons-react';
import { api, REPOSITORY_URL, type About } from '../api';
import { useLoad } from '../util';

/** Renders `code` spans in changelog text; everything else stays plain text. */
function Inline({ text }: { text: string }) {
  const parts = text.split(/(`[^`]+`)/g);
  return (
    <>
      {parts.map((p, i) =>
        p.startsWith('`') && p.endsWith('`') && p.length > 1 ? (
          <Text key={i} component="code" ff="monospace" fz="0.9em" px={4} bg="var(--mantine-color-default-hover)" style={{ borderRadius: 4 }}>
            {p.slice(1, -1)}
          </Text>
        ) : (
          <Fragment key={i}>{p}</Fragment>
        ),
      )}
    </>
  );
}

const displayVersion = (v?: string) => (!v ? '' : /^\d/.test(v) ? `v${v}` : v);

export function ChangelogModal({ about, opened, onClose }: { about: About | null; opened: boolean; onClose: () => void }) {
  const releases = about?.changelog ?? [];
  return (
    <Modal opened={opened} onClose={onClose} title={<Text fw={700}>What's new</Text>} size="lg" scrollAreaComponent={ScrollArea.Autosize}>
      <Stack gap="lg">
        {releases.length === 0 && <Text c="dimmed">No changelog available.</Text>}
        {releases.map((r, i) => (
          <Stack key={r.version} gap="xs">
            {i > 0 && <Divider />}
            <Group gap="xs" align="baseline">
              <Title order={4}>{displayVersion(r.version)}</Title>
              {r.date && (
                <Text size="sm" c="dimmed">
                  {r.date}
                </Text>
              )}
              {about && (r.version === about.version || r.version === about.version.replace(/^v/, '')) && (
                <Badge size="sm" variant="light" color="teal">
                  running
                </Badge>
              )}
            </Group>
            {r.sections.map((s) => (
              <Stack key={s.title} gap={4}>
                <Text fw={600} size="sm">
                  {s.title}
                </Text>
                <List size="sm" spacing={2}>
                  {s.items.map((it, j) => (
                    <List.Item key={j}>
                      <Inline text={it} />
                    </List.Item>
                  ))}
                </List>
              </Stack>
            ))}
          </Stack>
        ))}
        <Anchor href={`${about?.repository || REPOSITORY_URL}/blob/main/CHANGELOG.md`} target="_blank" rel="noopener noreferrer" size="sm">
          Full changelog on GitHub
        </Anchor>
      </Stack>
    </Modal>
  );
}

export function GitHubLink({ size = 'xs' }: { size?: 'xs' | 'sm' }) {
  return (
    <Anchor href={REPOSITORY_URL} target="_blank" rel="noopener noreferrer" c="dimmed" size={size}>
      <Group gap={4} wrap="nowrap">
        <IconBrandGithub size={14} />
        GitHub
      </Group>
    </Anchor>
  );
}

export default function Footer() {
  const { data: about } = useLoad(() => api.get<About>('/api/app/about'));
  const [open, setOpen] = useState(false);
  return (
    <Group h="100%" px="md" justify="space-between" wrap="nowrap" gap="md">
      <Text size="xs" c="dimmed" truncate>
        MinIO Manager {displayVersion(about?.version)}
      </Text>
      <Group gap="md" wrap="nowrap">
        <UnstyledButton onClick={() => setOpen(true)}>
          <Group gap={4} wrap="nowrap">
            <IconNews size={14} color="var(--mantine-color-dimmed)" />
            <Text size="xs" c="dimmed">
              Changelog
            </Text>
          </Group>
        </UnstyledButton>
        <GitHubLink />
      </Group>
      <ChangelogModal about={about} opened={open} onClose={() => setOpen(false)} />
    </Group>
  );
}
