import { useEffect, useMemo, useRef, useState } from 'react';
import { useParams, useSearchParams } from 'react-router-dom';
import { useNavigate } from '../nav';
import {
  ActionIcon,
  Alert,
  Anchor,
  Badge,
  Breadcrumbs,
  Button,
  Card,
  Checkbox,
  FileButton,
  Group,
  JsonInput,
  Modal,
  NumberInput,
  Progress,
  SegmentedControl,
  Select,
  SimpleGrid,
  Stack,
  Switch,
  Table,
  Tabs,
  Text,
  TextInput,
  Title,
  Tooltip,
  UnstyledButton,
} from '@mantine/core';
import { useLocalStorage } from '@mantine/hooks';
import { IconChevronDown, IconChevronUp, IconSelector, IconDownload, IconFile, IconFolder, IconFolderPlus, IconRefresh, IconSettings, IconTrash, IconUpload } from '@tabler/icons-react';
import { api, enc, serverUrl, type BucketDetail as BD, type ObjectEntry } from '../api';
import { act, confirmDanger, formatBytes, formatDate, LoadState, notifyErr, notifyOk, useLoad } from '../util';
import { PageHeader } from '../components/common';
import { DeleteBucketModal, units } from './Buckets';

type SortKey = 'name' | 'size' | 'date';

/** Sorts a folder listing; folders always stay on top (sorted by name). */
function sortObjects(list: ObjectEntry[], by: SortKey, desc: boolean): ObjectEntry[] {
  const dir = desc ? -1 : 1;
  const byName = (a: ObjectEntry, b: ObjectEntry) => a.name.localeCompare(b.name, undefined, { numeric: true, sensitivity: 'base' });
  const time = (o: ObjectEntry) => (o.lastModified ? new Date(o.lastModified).getTime() || 0 : 0);
  return [...list].sort((a, b) => {
    if (a.isFolder !== b.isFolder) return a.isFolder ? -1 : 1;
    if (a.isFolder) return by === 'name' ? dir * byName(a, b) : byName(a, b);
    const d = by === 'size' ? a.size - b.size : by === 'date' ? time(a) - time(b) : byName(a, b);
    return d !== 0 ? dir * d : byName(a, b);
  });
}

function SortTh({ label, by, sort, onSort }: { label: string; by: SortKey; sort: { by: SortKey; desc: boolean }; onSort: (by: SortKey) => void }) {
  const active = sort.by === by;
  const Icon = !active ? IconSelector : sort.desc ? IconChevronDown : IconChevronUp;
  return (
    <Table.Th aria-sort={active ? (sort.desc ? 'descending' : 'ascending') : 'none'}>
      <UnstyledButton onClick={() => onSort(by)} style={{ display: 'flex', alignItems: 'center', gap: 4, fontWeight: 'inherit', fontSize: 'inherit' }}>
        {label}
        <Icon size={14} stroke={1.8} style={{ opacity: active ? 1 : 0.4 }} />
      </UnstyledButton>
    </Table.Th>
  );
}

export default function BucketDetail() {
  const bucket = useParams().bucket!;
  const [params, setParams] = useSearchParams();
  const tab = params.get('tab') ?? 'objects';
  const navigate = useNavigate();
  const [deleting, setDeleting] = useState(false);

  return (
    <>
      <PageHeader title={bucket} crumbs={[{ label: 'Buckets', to: '/buckets' }]}>
        <Button color="red" variant="light" leftSection={<IconTrash size={16} />} onClick={() => setDeleting(true)}>
          Delete bucket
        </Button>
      </PageHeader>
      <Tabs
        value={tab}
        onChange={(v) => {
          const p = new URLSearchParams(params);
          p.set('tab', v ?? 'objects');
          setParams(p);
        }}
      >
        <Tabs.List mb="md">
          <Tabs.Tab value="objects" leftSection={<IconFolder size={16} />}>
            Objects
          </Tabs.Tab>
          <Tabs.Tab value="settings" leftSection={<IconSettings size={16} />}>
            Settings
          </Tabs.Tab>
        </Tabs.List>
        <Tabs.Panel value="objects">{tab === 'objects' && <ObjectBrowser bucket={bucket} />}</Tabs.Panel>
        <Tabs.Panel value="settings">{tab === 'settings' && <BucketSettings bucket={bucket} />}</Tabs.Panel>
      </Tabs>
      <DeleteBucketModal bucket={deleting ? bucket : null} onClose={() => setDeleting(false)} onDeleted={() => navigate('/buckets')} />
    </>
  );
}

// ---------- Object browser ----------

function ObjectBrowser({ bucket }: { bucket: string }) {
  const [params, setParams] = useSearchParams();
  const prefix = params.get('prefix') ?? '';
  const url = `/api/buckets/${enc(bucket)}/objects?prefix=${enc(prefix)}`;
  const { data, error, loading, reload } = useLoad(() => api.get<{ objects: ObjectEntry[]; truncated: boolean }>(url), [url]);
  const [selected, setSelected] = useState<string[]>([]);
  const [folderOpen, setFolderOpen] = useState(false);
  const [upload, setUpload] = useState<{ pct: number; name: string } | null>(null);
  const resetRef = useRef<() => void>(null);

  useEffect(() => setSelected([]), [url]);

  const go = (p: string) => {
    const n = new URLSearchParams(params);
    if (p) n.set('prefix', p);
    else n.delete('prefix');
    setParams(n);
  };

  const crumbs = useMemo(() => {
    const parts = prefix.split('/').filter(Boolean);
    return parts.map((part, i) => ({ label: part, prefix: parts.slice(0, i + 1).join('/') + '/' }));
  }, [prefix]);

  function doUpload(files: File[]) {
    if (!files.length) return;
    const fd = new FormData();
    for (const f of files) fd.append('file', f, (f as File & { webkitRelativePath?: string }).webkitRelativePath || f.name);
    const xhr = new XMLHttpRequest();
    xhr.open('POST', serverUrl(`/api/buckets/${enc(bucket)}/objects?prefix=${enc(prefix)}`));
    xhr.setRequestHeader('X-Requested-With', 'minio-manager');
    const label = files.length === 1 ? files[0].name : `${files.length} files`;
    setUpload({ pct: 0, name: label });
    xhr.upload.onprogress = (e) => e.lengthComputable && setUpload({ pct: Math.round((e.loaded / e.total) * 100), name: label });
    xhr.onload = () => {
      setUpload(null);
      resetRef.current?.();
      if (xhr.status >= 200 && xhr.status < 300) {
        notifyOk(`Uploaded ${label}`);
        reload();
      } else {
        let msg = xhr.statusText;
        try {
          msg = JSON.parse(xhr.responseText).error ?? msg;
        } catch {
          /* ignore */
        }
        notifyErr(new Error(msg));
      }
    };
    xhr.onerror = () => {
      setUpload(null);
      notifyErr(new Error('Upload failed'));
    };
    xhr.send(fd);
  }

  const removeSelected = () =>
    confirmDanger({
      title: 'Delete objects',
      message: (
        <>
          Delete {selected.length} item(s)? Folders are deleted with everything inside them.
          {selected.length <= 5 && (
            <>
              <br />
              {selected.map((s) => (
                <code key={s} style={{ display: 'block' }}>
                  {s}
                </code>
              ))}
            </>
          )}
        </>
      ),
      onConfirm: () => act(() => api.del(`/api/buckets/${enc(bucket)}/objects`, { keys: selected }), 'Deleted').then((okay) => { if (okay) void reload(); }),
    });

  const [sort, setSort] = useLocalStorage<{ by: SortKey; desc: boolean }>({ key: 'mm-object-sort', defaultValue: { by: 'name', desc: false } });
  const objects = useMemo(() => sortObjects(data?.objects ?? [], sort.by, sort.desc), [data, sort.by, sort.desc]);
  const toggleSort = (by: SortKey) =>
    // A new column starts newest/largest first for date and size, A-Z for name.
    setSort((cur) => (cur.by === by ? { by, desc: !cur.desc } : { by, desc: by !== 'name' }));
  const allSelected = objects.length > 0 && selected.length === objects.length;

  return (
    <>
      <Group justify="space-between" mb="sm">
        <Breadcrumbs>
          <Anchor size="sm" onClick={() => go('')}>
            {bucket}
          </Anchor>
          {crumbs.map((c) => (
            <Anchor key={c.prefix} size="sm" onClick={() => go(c.prefix)}>
              {c.label}
            </Anchor>
          ))}
        </Breadcrumbs>
        <Group gap="xs">
          <ActionIcon variant="default" size="lg" onClick={reload} loading={loading} aria-label="Refresh">
            <IconRefresh size={18} />
          </ActionIcon>
          {selected.length > 0 && (
            <Button color="red" variant="light" leftSection={<IconTrash size={16} />} onClick={removeSelected}>
              Delete ({selected.length})
            </Button>
          )}
          <Button variant="default" leftSection={<IconFolderPlus size={16} />} onClick={() => setFolderOpen(true)}>
            New folder
          </Button>
          <FileButton onChange={doUpload} multiple resetRef={resetRef}>
            {(props) => (
              <Button {...props} leftSection={<IconUpload size={16} />} disabled={!!upload}>
                Upload
              </Button>
            )}
          </FileButton>
        </Group>
      </Group>
      {upload && (
        <Card withBorder mb="sm" p="sm">
          <Text size="sm" mb={4}>
            Uploading {upload.name}… {upload.pct}%
          </Text>
          <Progress value={upload.pct} animated />
        </Card>
      )}
      <LoadState loading={loading} error={error} empty={!data} />
      {data && (
        <Table.ScrollContainer minWidth={650}>
          <Table highlightOnHover verticalSpacing={6}>
            <Table.Thead>
              <Table.Tr>
                <Table.Th w={40}>
                  <Checkbox
                    checked={allSelected}
                    indeterminate={selected.length > 0 && !allSelected}
                    onChange={() => setSelected(allSelected ? [] : objects.map((o) => o.key))}
                    aria-label="Select all"
                  />
                </Table.Th>
                <SortTh label="Name" by="name" sort={sort} onSort={toggleSort} />
                <SortTh label="Size" by="size" sort={sort} onSort={toggleSort} />
                <SortTh label="Last modified" by="date" sort={sort} onSort={toggleSort} />
                <Table.Th w={50} />
              </Table.Tr>
            </Table.Thead>
            <Table.Tbody>
              {prefix && (
                <Table.Tr style={{ cursor: 'pointer' }} onClick={() => go(crumbs.length > 1 ? crumbs[crumbs.length - 2].prefix : '')}>
                  <Table.Td />
                  <Table.Td colSpan={4}>
                    <Group gap="xs">
                      <IconFolder size={16} />
                      <Text size="sm">..</Text>
                    </Group>
                  </Table.Td>
                </Table.Tr>
              )}
              {objects.map((o) => (
                <Table.Tr key={o.key}>
                  <Table.Td>
                    <Checkbox
                      checked={selected.includes(o.key)}
                      onChange={(e) => {
                        const on = e.currentTarget.checked;
                        setSelected((s) => (on ? [...s, o.key] : s.filter((k) => k !== o.key)));
                      }}
                      aria-label={`Select ${o.name}`}
                    />
                  </Table.Td>
                  <Table.Td>
                    {o.isFolder ? (
                      <Anchor size="sm" onClick={() => go(o.key)}>
                        <Group gap="xs" wrap="nowrap">
                          <IconFolder size={16} />
                          {o.name}
                        </Group>
                      </Anchor>
                    ) : (
                      <Group gap="xs" wrap="nowrap">
                        <IconFile size={16} />
                        <Text size="sm">{o.name}</Text>
                      </Group>
                    )}
                  </Table.Td>
                  <Table.Td>
                    <Text size="sm">{o.isFolder ? '–' : formatBytes(o.size)}</Text>
                  </Table.Td>
                  <Table.Td>
                    <Text size="sm">{formatDate(o.lastModified)}</Text>
                  </Table.Td>
                  <Table.Td>
                    {!o.isFolder && (
                      <Tooltip label="Download">
                        <ActionIcon
                          variant="subtle"
                          color="gray"
                          component="a"
                          href={serverUrl(`/api/buckets/${enc(bucket)}/download?key=${enc(o.key)}`)}
                          download
                          aria-label={`Download ${o.name}`}
                        >
                          <IconDownload size={16} />
                        </ActionIcon>
                      </Tooltip>
                    )}
                  </Table.Td>
                </Table.Tr>
              ))}
              {objects.length === 0 && (
                <Table.Tr>
                  <Table.Td colSpan={5}>
                    <Text c="dimmed" ta="center" py="md">
                      This folder is empty
                    </Text>
                  </Table.Td>
                </Table.Tr>
              )}
            </Table.Tbody>
          </Table>
        </Table.ScrollContainer>
      )}
      {data?.truncated && (
        <Alert color="yellow" mt="sm">
          Only the first 1000 entries are shown (in name order from MinIO); sorting applies to these entries only.
        </Alert>
      )}
      <NewFolderModal
        opened={folderOpen}
        onClose={() => setFolderOpen(false)}
        onCreate={async (name) => {
          const okay = await act(() => api.post(`/api/buckets/${enc(bucket)}/folders`, { prefix, name }), 'Folder created');
          if (okay) {
            setFolderOpen(false);
            go(prefix + name.replace(/^\/+|\/+$/g, '') + '/');
          }
        }}
      />
    </>
  );
}

function NewFolderModal({ opened, onClose, onCreate }: { opened: boolean; onClose: () => void; onCreate: (name: string) => void }) {
  const [name, setName] = useState('');
  return (
    <Modal opened={opened} onClose={onClose} title="New folder">
      <form
        onSubmit={(e) => {
          e.preventDefault();
          onCreate(name);
          setName('');
        }}
      >
        <Stack>
          <TextInput label="Folder name" value={name} onChange={(e) => setName(e.currentTarget.value)} required data-autofocus />
          <Group justify="flex-end">
            <Button variant="default" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit">Create</Button>
          </Group>
        </Stack>
      </form>
    </Modal>
  );
}

// ---------- Settings ----------

const anonOptions = [
  { value: 'private', label: 'Private' },
  { value: 'download', label: 'Public read' },
  { value: 'upload', label: 'Public write' },
  { value: 'public', label: 'Public read/write' },
  { value: 'custom', label: 'Custom' },
];

function splitQuota(bytes?: number): { amount: number | string; unit: string } {
  if (!bytes) return { amount: '', unit: units[1].value };
  for (const u of [...units].reverse()) {
    const n = Number(u.value);
    if (bytes % n === 0) return { amount: bytes / n, unit: u.value };
  }
  return { amount: +(bytes / 1024 ** 3).toFixed(3), unit: units[1].value };
}

function BucketSettings({ bucket }: { bucket: string }) {
  const base = `/api/buckets/${enc(bucket)}`;
  const { data, error, loading, reload } = useLoad(() => api.get<BD>(base), [base]);
  const [quota, setQuota] = useState<number | string>('');
  const [unit, setUnit] = useState(units[1].value);
  const [anon, setAnon] = useState('private');
  const [policy, setPolicy] = useState('');

  useEffect(() => {
    if (!data) return;
    const q = splitQuota(data.quota);
    setQuota(q.amount);
    setUnit(q.unit);
    setAnon(data.anonymous ?? 'private');
    let p = data.bucketPolicy ?? '';
    try {
      if (p) p = JSON.stringify(JSON.parse(p), null, 2);
    } catch {
      /* keep raw */
    }
    setPolicy(p);
  }, [data]);

  if (!data) return <LoadState loading={loading} error={error} empty />;
  const errs = data.errors ?? {};
  const versioningOn = data.versioning === 'Enabled';

  return (
    <SimpleGrid cols={{ base: 1, md: 2 }}>
      <Card withBorder>
        <Title order={5} mb="sm">
          Versioning
        </Title>
        {errs.versioning ? (
          <Text c="red" size="sm">
            {errs.versioning}
          </Text>
        ) : (
          <>
            <Switch
              label={versioningOn ? 'Enabled' : data.versioning === 'Suspended' ? 'Suspended' : 'Off'}
              checked={versioningOn}
              disabled={data.objectLock}
              onChange={(e) => act(() => api.put(`${base}/versioning`, { enabled: e.currentTarget.checked }), 'Versioning updated').then(reload)}
            />
            <Text size="xs" c="dimmed" mt="sm">
              {data.objectLock
                ? 'Object locking is on for this bucket, so versioning must stay on.'
                : 'Keeps older versions of overwritten or deleted objects. Once enabled, versioning can only be suspended.'}
            </Text>
          </>
        )}
        <Group mt="md" gap="xs">
          <Text size="sm" fw={500}>
            Object locking:
          </Text>
          <Badge variant="light" color={data.objectLock ? 'orange' : 'gray'}>
            {data.objectLock ? `on${data.objectLockMode ? ` (${data.objectLockMode})` : ''}` : 'off'}
          </Badge>
        </Group>
      </Card>

      <Card withBorder>
        <Title order={5} mb="sm">
          Quota
        </Title>
        {errs.quota && !data.quota ? (
          <Text size="sm" c="dimmed">
            {errs.quota}
          </Text>
        ) : null}
        <Group align="flex-end">
          <NumberInput label="Hard quota" min={0} value={quota} onChange={setQuota} placeholder="No quota" style={{ flex: 1 }} />
          <Select data={units} value={unit} onChange={(v) => setUnit(v ?? units[1].value)} allowDeselect={false} w={100} />
        </Group>
        <Group justify="space-between" mt="sm">
          <Text size="xs" c="dimmed">
            Current: {data.quota ? formatBytes(data.quota) : 'none'}
          </Text>
          <Group gap="xs">
            {!!data.quota && (
              <Button size="xs" variant="default" onClick={() => act(() => api.put(`${base}/quota`, { size: 0 }), 'Quota removed').then(reload)}>
                Remove
              </Button>
            )}
            <Button
              size="xs"
              disabled={!(Number(quota) > 0)}
              onClick={() => act(() => api.put(`${base}/quota`, { size: Math.round(Number(quota) * Number(unit)) }), 'Quota saved').then(reload)}
            >
              Save quota
            </Button>
          </Group>
        </Group>
      </Card>

      <Card withBorder style={{ gridColumn: '1 / -1' }}>
        <Title order={5} mb="sm">
          Anonymous access
        </Title>
        {errs.anonymous ? (
          <Text c="red" size="sm">
            {errs.anonymous}
          </Text>
        ) : (
          <Stack>
            <SegmentedControl data={anonOptions} value={anon} onChange={setAnon} />
            <Text size="xs" c="dimmed">
              {anon === 'private' && 'Only authenticated users with a matching policy can access this bucket.'}
              {anon === 'download' && 'Anyone with the URL can list and download objects, without logging in.'}
              {anon === 'upload' && 'Anyone can upload objects, without logging in.'}
              {anon === 'public' && 'Anyone can list, download, upload and delete objects. Use with great care.'}
              {anon === 'custom' && 'Edit the raw bucket policy.'}
            </Text>
            {anon === 'custom' && (
              <JsonInput value={policy} onChange={setPolicy} validationError="Invalid JSON" formatOnBlur autosize minRows={8} maxRows={30} styles={{ input: { fontFamily: 'ui-monospace, Consolas, monospace', fontSize: 13 } }} />
            )}
            {(anon === 'upload' || anon === 'public') && <Alert color="red">Anonymous write access lets anyone on the internet fill or wipe this bucket.</Alert>}
            <Group justify="flex-end">
              <Button
                disabled={anon === data.anonymous && anon !== 'custom'}
                onClick={() => act(() => api.put(`${base}/anonymous`, { preset: anon, policy }), 'Anonymous access updated').then(reload)}
              >
                Apply
              </Button>
            </Group>
          </Stack>
        )}
      </Card>
    </SimpleGrid>
  );
}
