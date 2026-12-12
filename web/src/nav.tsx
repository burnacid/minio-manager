import { forwardRef, useCallback } from 'react';
import { Link as RouterLink, useNavigate as useRouterNavigate, useParams, type LinkProps, type NavigateOptions } from 'react-router-dom';

/** Returns a function that maps an absolute in-server path like '/users' to '/s/{sid}/users'. */
export function useServerPath() {
  const { sid } = useParams();
  return useCallback(
    (to: string) => {
      if (!sid || !to.startsWith('/')) return to;
      return `/s/${encodeURIComponent(sid)}${to === '/' ? '' : to}`;
    },
    [sid],
  );
}

/** Link that resolves absolute paths inside the active server. */
export const Link = forwardRef<HTMLAnchorElement, LinkProps>(function Link({ to, ...rest }, ref) {
  const sp = useServerPath();
  return <RouterLink ref={ref} to={typeof to === 'string' ? sp(to) : to} {...rest} />;
});

/** useNavigate that resolves absolute paths inside the active server. */
export function useNavigate() {
  const navigate = useRouterNavigate();
  const sp = useServerPath();
  return useCallback(
    (to: string | number, opts?: NavigateOptions) => {
      if (typeof to === 'number') navigate(to);
      else navigate(sp(to), opts);
    },
    [navigate, sp],
  );
}
