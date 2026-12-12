import { useEffect, useState } from 'react';
import {
  ActionIcon,
  Alert,
  Anchor,
  Breadcrumbs,
  Button,
  Code,
  Group,
  Modal,
  MultiSelect,
  TagsInput,
  Stack,
  Text,
  TextInput,
  Title,
  Tooltip,
  type MultiSelectProps,
} from '@mantine/core';
import { Link } from '../nav';
import { IconCheck, IconCopy, IconSearch } from '@tabler/icons-react';
import { api, type Group as GroupT, type Policy, type User } from '../api';
import { useCopy } from '../util';

export function PageHeader({
  title,
  crumbs,
  children,
}: {
  title: React.ReactNode;
  crumbs?: { label: string; to: string }[];
  children?: React.ReactNode;
}) {
  return (
    <Stack gap={4} mb="lg">
      {crumbs && (
        <Breadcrumbs>
          {crumbs.map((c) => (
            <Anchor key={c.to} component={Link} to={c.to} size="sm">
              {c.label}
            </Anchor>
          ))}
        </Breadcrumbs>
      )}
      <Group justify="space-between" align="center">
        <Title order={2}>{title}</Title>
        <Group gap="xs">{children}</Group>
      </Group>
    </Stack>
  );
}

export function SearchBox({ value, onChange, placeholder }: { value: string; onChange: (v: string) => void; placeholder?: string }) {
  return (
    <TextInput
      leftSection={<IconSearch size={16} />}
      placeholder={placeholder ?? 'Search'}
      value={value}
      onChange={(e) => onChange(e.currentTarget.value)}
      w={260}
    />
  );
}

export function Copy({ value }: { value: string }) {
  const [copied, copy] = useCopy();
  return (
    <Tooltip label={copied ? 'Copied' : 'Copy'} withArrow>
      <ActionIcon color={copied ? 'teal' : 'gray'} variant="subtle" onClick={() => copy(value)} aria-label="Copy">
        {copied ? <IconCheck size={16} /> : <IconCopy size={16} />}
      </ActionIcon>
    </Tooltip>
  );
}

/** Shows freshly created credentials exactly once. */
export function CredentialsModal({ creds, onClose, title }: { creds: { accessKey: string; secretKey: string } | null; onClose: () => void; title?: string }) {
  const blob = creds ? JSON.stringify({ accessKey: creds.accessKey, secretKey: creds.secretKey }, null, 2) : '';
  return (
    <Modal opened={!!creds} onClose={onClose} title={title ?? 'Access key created'} size="lg" closeOnClickOutside={false}>
      {creds && (
        <Stack>
          <Alert color="yellow">Copy the secret key now. It is not shown again.</Alert>
          <div>
            <Text size="sm" fw={500}>
              Access key
            </Text>
            <Group gap={4} wrap="nowrap">
              <Code style={{ fontSize: 14 }}>{creds.accessKey}</Code>
              <Copy value={creds.accessKey} />
            </Group>
          </div>
          <div>
            <Text size="sm" fw={500}>
              Secret key
            </Text>
            <Group gap={4} wrap="nowrap">
              <Code style={{ fontSize: 14, wordBreak: 'break-all' }}>{creds.secretKey}</Code>
              <Copy value={creds.secretKey} />
            </Group>
          </div>
          <Group justify="space-between">
            <Button
              variant="default"
              onClick={() => {
                const a = document.createElement('a');
                a.href = URL.createObjectURL(new Blob([blob], { type: 'application/json' }));
                a.download = `credentials-${creds.accessKey}.json`;
                a.click();
                URL.revokeObjectURL(a.href);
              }}
            >
              Download JSON
            </Button>
            <Button onClick={onClose}>I have saved it</Button>
          </Group>
        </Stack>
      )}
    </Modal>
  );
}

function useNames<T extends { name: string }>(url: string) {
  const [names, setNames] = useState<string[]>([]);
  useEffect(() => {
    api
      .get<T[]>(url)
      .then((list) => setNames(list.map((x) => x.name)))
      .catch(() => setNames([]));
  }, [url]);
  return names;
}

type PickerProps = Omit<MultiSelectProps, 'data'> & { extra?: string[] };

function mergeData(names: string[], value?: string[], extra?: string[]) {
  return Array.from(new Set([...names, ...(value ?? []), ...(extra ?? [])])).sort((a, b) => a.localeCompare(b));
}

export function PolicyPicker(props: PickerProps) {
  const names = useNames<Policy>('/api/policies');
  return <MultiSelect searchable clearable placeholder="Choose policies" {...props} data={mergeData(names, props.value, props.extra)} />;
}

export function GroupPicker(props: PickerProps) {
  const names = useNames<GroupT>('/api/groups');
  return <MultiSelect searchable clearable placeholder="Choose groups" {...props} data={mergeData(names, props.value, props.extra)} />;
}

export function UserPicker(props: PickerProps) {
  const names = useNames<User>('/api/users');
  return <MultiSelect searchable clearable placeholder="Choose users" {...props} data={mergeData(names, props.value, props.extra)} />;
}

/** Bucket names or patterns; free text allowed (wildcards, ${aws:username}). */
export function BucketPicker({ value, onChange, label, style, description }: { value: string[]; onChange: (v: string[]) => void; label?: string; style?: React.CSSProperties; description?: string }) {
  const names = useNames<{ name: string }>('/api/buckets');
  return (
    <TagsInput
      label={label}
      description={description}
      style={style}
      placeholder="Pick or type a bucket / pattern, then Enter"
      value={value}
      onChange={onChange}
      data={mergeData(names, value, ['*', '${aws:username}', '${aws:username}-*'])}
      clearable
      acceptValueOnBlur
      splitChars={[',', ' ']}
    />
  );
}
