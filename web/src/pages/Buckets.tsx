import { useMemo, useState } from 'react';
import { Link, useNavigate } from '../nav';
import { ActionIcon, Anchor, Badge, Button, Checkbox, Group, Modal, NumberInput, Select, Stack, Table, Text, TextInput, Tooltip, UnstyledButton } from '@mantine/core';
import { IconCheck, IconCopy, IconPlus, IconRefresh, IconTrash } from '@tabler/icons-react';
import { api, enc, type Bucket } from '../api';
import { act, formatBytes, formatDate, LoadState, notifyOk, useCopy, useLoad } from '../util';
import { PageHeader, SearchBox } from '../components/common';
import { useAuth } from '../auth';

export const units = [
  { value: String(1024 ** 2), label: 'MiB' },
  { value: String(1024 ** 3), label: 'GiB' },
  { value: String(1024 ** 4), label: 'TiB' },
];

export default function Buckets() {
  const { data, error, loading, reload } = useLoad(() => api.get<Bucket[]>('/api/buckets'));
  const [q, setQ] = useState('');
  const [creating, setCreating] = useState(false);
  const [deleting, setDeleting] = useState<string | null>(null);
  const navigate = useNavigate();
  const rows = useMemo(() => (data ?? []).filter((b) => !q || b.name.includes(q.toLowerCase())), [data, q]);
  const { createBucket } = useAuth().me;
  const canCreate = createBucket.unrestricted || createBucket.patterns.length > 0;

  return (
    <>
      <PageHeader title="Buckets">
        <SearchBox value={q} onChange={setQ} placeholder="Search buckets" />
        <ActionIcon variant="default" size="lg" onClick={reload} loading={loading} aria-label="Refresh">
          <IconRefresh size={18} />
        </ActionIcon>
        {canCreate && (
          <Button leftSection={<IconPlus size={16} />} onClick={() => setCreating(true)}>
            Create bucket
          </Button>
        )}
      </PageHeader>
      <LoadState loading={loading} error={error} empty={!data} />
      {data && (
        <Table.ScrollContainer minWidth={700}>
          <Table highlightOnHover verticalSpacing="sm">
            <Table.Thead>
              <Table.Tr>
                <Table.Th>Name</Table.Th>
                <Table.Th>Size</Table.Th>
                <Table.Th>Objects</Table.Th>
                <Table.Th>Your access</Table.Th>
                <Table.Th>Created</Table.Th>
                <Table.Th w={50} />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {rows.map((b) => (
                <Table.Tr key={b.name}>
                  <Table.Td>
                    <Anchor component={Link} to={`/buckets/${enc(b.name)}`} fw={500}>
                      {b.name}
                    </Anchor>
                  </Table.Td>
                  <Table.Td>{formatBytes(b.size)}</Table.Td>
                  <Table.Td>{b.objects?.toLocaleString() ?? '–'}</Table.Td>
                  <Table.Td>
                    <Group gap={4}>
                      {b.read && (
                        <Badge variant="light" color="teal" size="sm">
                          read
                        </Badge>
                      )}
                      {b.write && (
                        <Badge variant="light" color="orange" size="sm">
                          write
                        </Badge>
                      )}
                    </Group>
                  </Table.Td>
                  <Table.Td>{formatDate(b.created)}</Table.Td>
                  <Table.Td>
                    <ActionIcon variant="subtle" color="red" onClick={() => setDeleting(b.name)} aria-label="Delete bucket">
                      <IconTrash size={16} />
                    </ActionIcon>
                  </Table.Td>
                </Table.Tr>
              ))}
              {rows.length === 0 && (
                <Table.Tr>
                  <Table.Td colSpan={6}>
                    <Text c="dimmed" ta="center" py="md">
                      No buckets found
                    </Text>
                  </Table.Td>
                </Table.Tr>
              )}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      <Text size="xs" c="dimmed" mt="sm">
        Sizes come from MinIO's background usage scanner and may lag behind recent changes.
      </Text>
      <CreateBucketModal
        opened={creating}
        onClose={() => setCreating(false)}
        onCreated={(n) => {
          setCreating(false);
          navigate(`/buckets/${enc(n)}`);
        }}
      />
      <DeleteBucketModal
        bucket={deleting}
        onClose={() => setDeleting(null)}
        onDeleted={() => {
          setDeleting(null);
          reload();
        }}
      />
    </>
  );
}

type NameRule = { pattern: string; kind: 'prefix' | 'exact' | 'glob'; prefix: string };

function toRule(pattern: string): NameRule {
  const wild = /[*?]/;
  if (!wild.test(pattern)) return { pattern, kind: 'exact', prefix: pattern };
  if (pattern.endsWith('*') && !wild.test(pattern.slice(0, -1))) return { pattern, kind: 'prefix', prefix: pattern.slice(0, -1) };
  return { pattern, kind: 'glob', prefix: '' };
}

function globMatch(pattern: string, s: string) {
  const re = '^' + pattern.replace(/[.+^${}()|[\]\\]/g, '\\$&').replace(/\*/g, '.*').replace(/\?/g, '.') + '$';
  return new RegExp(re).test(s);
}

const bucketNameRe = /^[a-z0-9][a-z0-9.-]{1,61}[a-z0-9]$/;

function CreateBucketModal({ opened, onClose, onCreated }: { opened: boolean; onClose: () => void; onCreated: (n: string) => void }) {
  const { me } = useAuth();
  const scope = me.createBucket;
  const rules = useMemo(() => (scope.unrestricted ? [] : scope.patterns.map(toRule)), [scope]);
  const [ruleIdx, setRuleIdx] = useState(0);
  const rule: NameRule | undefined = rules[ruleIdx];
  const [input, setInput] = useState('');
  const [versioning, setVersioning] = useState(false);
  const [objectLock, setObjectLock] = useState(false);
  const [quota, setQuota] = useState<number | string>('');
  const [unit, setUnit] = useState(units[1].value);
  const [busy, setBusy] = useState(false);

  // The full bucket name: forced prefix + typed part, the fixed name, or free text.
  const name = !rule ? input : rule.kind === 'prefix' ? rule.prefix + input : rule.kind === 'exact' ? rule.pattern : input;
  const fitsRule = !rule || rule.kind !== 'glob' || globMatch(rule.pattern, name);
  const validName = bucketNameRe.test(name) && fitsRule;
  const prefixInvalid = !!rule && rule.kind !== 'glob' && rule.prefix !== rule.prefix.toLowerCase();

  let nameError: string | undefined;
  if (prefixInvalid) nameError = `Your allowed bucket names start with "${rule!.prefix}", which has capital letters. Bucket names must be lowercase, so ask an admin to rename your user or adjust your policy.`;
  else if ((input || rule?.kind === 'exact') && !bucketNameRe.test(name)) nameError = 'Invalid bucket name';
  else if (input && !fitsRule) nameError = `The name must match ${rule!.pattern}`;

  const reset = () => {
    setInput('');
    setVersioning(false);
    setObjectLock(false);
    setQuota('');
  };

  return (
    <Modal opened={opened} onClose={onClose} title="Create bucket">
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          setBusy(true);
          const q = me.isAdmin && Number(quota) > 0 ? Math.round(Number(quota) * Number(unit)) : 0;
          let existed = false;
          const okay = await act(async () => {
            const res = await api.post<{ name: string; existed?: boolean }>('/api/buckets', { name, versioning, objectLock, quota: q });
            existed = !!res.existed;
          });
          setBusy(false);
          if (okay) {
            notifyOk(existed ? `Bucket ${name} already exists and is yours; opening it` : 'Bucket created');
            reset();
            onCreated(name);
          }
        }}
      >
        <Stack>
          {rules.length > 1 && (
            <Select
              label="Allowed names"
              description="Your policy lets you create buckets matching these names"
              data={rules.map((r, i) => ({ value: String(i), label: r.kind === 'prefix' ? `${r.prefix}…` : r.pattern }))}
              value={String(ruleIdx)}
              onChange={(v) => {
                setRuleIdx(Number(v ?? 0));
                setInput('');
              }}
              allowDeselect={false}
            />
          )}
          {rule?.kind === 'exact' ? (
            <TextInput label="Bucket name" description="Your policy allows exactly this bucket name" value={name} readOnly error={nameError} />
          ) : rule?.kind === 'prefix' ? (
            <TextInput
              label="Bucket name"
              description={`Your policy only allows names starting with "${rule.prefix}". Lowercase letters, digits, dots and hyphens.`}
              leftSection={
                <Text size="sm" fw={600} c="dimmed" style={{ whiteSpace: 'nowrap' }}>
                  {rule.prefix}
                </Text>
              }
              leftSectionWidth={Math.max(36, rule.prefix.length * 8.6 + 18)}
              leftSectionPointerEvents="none"
              value={input}
              onChange={(e) => setInput(e.currentTarget.value.toLowerCase())}
              placeholder="name"
              error={nameError}
              disabled={prefixInvalid}
              required
              data-autofocus
            />
          ) : (
            <TextInput
              label="Bucket name"
              description={rule ? `Must match ${rule.pattern}` : '3–63 characters: lowercase letters, digits, dots and hyphens'}
              value={input}
              onChange={(e) => setInput(e.currentTarget.value.toLowerCase())}
              error={nameError}
              required
              data-autofocus
            />
          )}
          {rule && name && validName && (
            <Text size="xs" c="dimmed" mt={-8}>
              Will be created as <b>{name}</b>
            </Text>
          )}
          <Checkbox label="Enable versioning" checked={versioning || objectLock} disabled={objectLock} onChange={(e) => setVersioning(e.currentTarget.checked)} />
          <Checkbox
            label="Enable object locking"
            description="Can only be set when creating the bucket. Turns on versioning."
            checked={objectLock}
            onChange={(e) => setObjectLock(e.currentTarget.checked)}
          />
          {me.isAdmin && (
            <Group align="flex-end" grow>
              <NumberInput label="Quota (optional)" min={0} value={quota} onChange={setQuota} placeholder="No quota" />
              <Select data={units} value={unit} onChange={(v) => setUnit(v ?? units[1].value)} allowDeselect={false} />
            </Group>
          )}
          <Group justify="flex-end">
            <Button variant="default" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" loading={busy} disabled={!validName || prefixInvalid}>
              Create
            </Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}

export function DeleteBucketModal({ bucket, onClose, onDeleted }: { bucket: string | null; onClose: () => void; onDeleted: () => void }) {
  const [typed, setTyped] = useState('');
  const [force, setForce] = useState(false);
  const [copied, copy] = useCopy();
  const [busy, setBusy] = useState(false);
  const close = () => {
    setTyped('');
    setForce(false);
    onClose();
  };
  return (
    <Modal opened={!!bucket} onClose={close} title="Delete bucket">
      <Stack>
        <Text size="sm">
          This deletes bucket{' '}
          <Tooltip label={copied ? 'Copied' : 'Click to copy'} withArrow opened={copied || undefined}>
            <UnstyledButton
              onClick={() => copy(bucket ?? '')}
              aria-label={`Copy bucket name ${bucket}`}
              style={{ fontWeight: 700, borderBottom: '1px dashed currentColor', cursor: 'copy' }}
              c={copied ? 'teal' : undefined}
            >
              {bucket}
              {copied ? <IconCheck size={13} style={{ marginLeft: 4, verticalAlign: -2 }} /> : <IconCopy size={13} style={{ marginLeft: 4, verticalAlign: -2, opacity: 0.6 }} />}
            </UnstyledButton>
          </Tooltip>
          . Type the bucket name to confirm.
        </Text>
        <TextInput value={typed} onChange={(e) => setTyped(e.currentTarget.value)} placeholder={bucket ?? ''} data-autofocus />
        <Checkbox color="red" label="Also delete all objects in the bucket (cannot be undone)" checked={force} onChange={(e) => setForce(e.currentTarget.checked)} />
        <Group justify="flex-end">
          <Button variant="default" onClick={close}>
            Cancel
          </Button>
          <Button
            color="red"
            disabled={typed !== bucket}
            loading={busy}
            onClick={async () => {
              setBusy(true);
              const okay = await act(() => api.del(`/api/buckets/${enc(bucket!)}${force ? '?force=true' : ''}`), 'Bucket deleted');
              setBusy(false);
              if (okay) {
                setTyped('');
                setForce(false);
                onDeleted();
              }
            }}
          >
            Delete bucket
          </Button>
        </Group>
      </Stack>
    </Modal>
  );
}
