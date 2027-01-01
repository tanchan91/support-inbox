// Loads demo data into Support Inbox through the public API; it does not touch the database.
// Run: node examples/seed-demo.mjs (needs Node 24+, no packages to install). Running it many times is still safe.
import { createHash } from 'node:crypto';

// Goes through the web port (nginx) so it reaches both intake and api
const API_URL = process.env.API_URL ?? 'http://localhost:3000';
const INBOUND_TOKEN = process.env.INBOUND_TOKEN ?? 'local-inbound-token';
const AGENT_EMAIL = process.env.SEED_AGENT_EMAIL ?? 'agent@example.com';
const AGENT_PASSWORD = process.env.SEED_AGENT_PASSWORD ?? 'local-agent-password';

if (Number(process.versions.node.split('.')[0]) < 24) {
  console.error('Cần Node 24 trở lên.');
  process.exit(1);
}
const base = new URL(API_URL);
// Only allow a local machine, so fake data is not loaded into a real system
if (!['localhost', '127.0.0.1', '[::1]'].includes(base.hostname)) {
  console.error(`Từ chối chạy: API_URL phải là localhost, 127.0.0.1 hoặc [::1], hiện là ${base.hostname}.`);
  process.exit(1);
}

// Fake customers; every email uses the example.com domain
const cu = (body) => ({ from: 'customer', body });
const ag = (body) => ({ from: 'agent', body });
const conv = (id, channel, name, email, subject, turns, closed = false) =>
  ({ id, channel, name, email, subject, turns, ...(closed && { closed: true }) });

const CONVERSATIONS = [
  conv('c01', 'web', 'Nguyễn Minh Anh', 'minh.anh@example.com', 'Đơn hàng giao trễ hơn dự kiến', [cu('Chào shop, đơn DH-2701 đặt hôm 28/12 đến nay vẫn chưa được giao. Shop kiểm tra giúp mình với ạ.')]),
  conv('c02', 'email', 'Phạm Thu Hằng', 'thu.hang@example.com', 'Áo size M bị rộng, muốn đổi size S', [cu('Mình nhận áo sơ mi trắng mã SM-204 nhưng size M rộng hơn bảng size nhiều.\n\nMình muốn đổi sang size S, shop hỗ trợ đổi không và có mất phí không ạ?'), ag('Chào chị Hằng, shop hỗ trợ đổi size trong 7 ngày kể từ khi nhận hàng. Chị gửi giúp shop ảnh tem và hóa đơn để tạo yêu cầu đổi nhé.'), cu('Dạ mình gửi ảnh rồi ạ. Nhờ shop xác nhận giúp mình được đổi miễn phí.')]),
  conv('c03', 'facebook', 'Võ Đức Thịnh', 'duc.thinh@example.com', 'Không đăng nhập được tài khoản', [cu('Mình bấm quên mật khẩu nhưng không thấy email xác nhận đâu cả. Nhờ shop hỗ trợ.')]),
  conv('c04', 'zalo', 'Đặng Ngọc Ánh', 'ngoc.anh@example.com', 'Mã giảm giá không áp dụng được', [cu('Mình nhập mã GIAMNAM27 ở bước thanh toán nhưng báo đã hết hạn. Mã này mình thấy trên trang chủ hôm qua mà.')]),
  conv('c05', 'email', 'Trần Thị Hà', 'ha.tran@example.com', 'Hoàn tiền cho đơn đã hủy', [cu('Chào shop, mình hủy đơn DH-2612 từ tuần trước nhưng chưa thấy tiền hoàn về thẻ.'), ag('Chào chị Hà, shop đã gửi yêu cầu hoàn tiền sang ngân hàng. Thường mất 3 đến 5 ngày làm việc để tiền về tài khoản.'), cu('Cảm ơn shop, mình đã nhận được tiền rồi ạ.'), ag('Dạ, shop rất vui được hỗ trợ chị. Chúc chị một ngày tốt lành!')], true),
  conv('c06', 'email', 'Trần Thị Hà', 'ha.tran@example.com', 'Xin hóa đơn VAT cho đơn DH-2704', [cu('Chào shop, cho mình xin hóa đơn VAT cho đơn DH-2704. Thông tin xuất hóa đơn mình đã ghi trong phần ghi chú đơn hàng.')]),
  conv('c07', 'web', 'Bùi Quang Huy', 'quang.huy@example.com', 'Đổi địa chỉ giao hàng', [cu('Đơn DH-2705 chưa giao, mình muốn đổi địa chỉ nhận sang Quận 7, TP. Hồ Chí Minh. Shop đổi giúp mình được không ạ?')]),
  conv('c08', 'zalo', 'Lý Thảo Vy', 'thao.vy@example.com', 'Bảo hành tai nghe bị rè', [cu('Tai nghe mua tháng trước, tai trái bị rè khi nghe nhạc to.'), ag('Chào bạn Vy, bạn gửi giúp shop video ngắn lúc lỗi và số serial in trên hộp để shop kiểm tra bảo hành nhé.'), cu('Mình gửi rồi đó shop, nhờ kiểm tra giúp mình nhanh nhé.')]),
  conv('c09', 'email', 'Hoàng Gia Bảo', 'gia.bao@example.com', 'Báo giá đặt số lượng lớn', [cu('Chào shop,\n\nPhòng hành chính mình cần đặt 120 bộ ấm chén sứ làm quà tặng nhân viên vào cuối tháng này. Shop có giá theo số lượng không, thời gian giao tối thiểu là bao lâu?\n\nMình cũng cần khắc logo lên sản phẩm, nhờ shop báo giúp chi phí. Cảm ơn shop.')]),
  conv('c10', 'web', 'Lê Văn Khoa', 'van.khoa@example.com', 'Bị trừ tiền hai lần cho một đơn', [cu('Hôm nay mình thanh toán đơn DH-2708 bằng thẻ và thấy bị trừ tiền hai lần, cùng số tiền 1.250.000 đ. Nhờ shop kiểm tra và hoàn lại khoản bị trừ thừa.')]),
  conv('c11', 'facebook', 'Lê Văn Khoa', 'van.khoa@example.com', 'Link theo dõi vận đơn không mở được', [cu('Shop ơi, link https://example.com/tra-cuu/ma-van-don-8841 sao không mở được vậy ạ?')]),
  conv('c12', 'web', 'Ngô Bích Ngọc', 'bich.ngoc@example.com', 'Không tra cứu được mã đơn', [cu('Mình nhập mã DH2701ABCDEFGHJKLMNPQRSTUVWXYZ0123456789ABCDEFGHJKLMNPQRSTUVWXYZ0123456789ABCDEFGHJKLMNPQRSTUVWXYZ0123456789 vào ô tra cứu nhưng báo không tìm thấy. Mình đã copy đúng từ email xác nhận.')]),
  conv('c13', 'facebook', 'Đinh Hữu Phúc', 'huu.phuc@example.com', 'Xin hóa đơn điện tử', [cu('Shop cho mình xin hóa đơn điện tử cho đơn đặt hôm qua. Email nhận hóa đơn là cùng địa chỉ đặt hàng ạ.')]),
  conv('c14', 'zalo', 'Vũ Khánh Linh', 'khanh.linh@example.com', 'Hỏi chất liệu túi xách', [cu('Túi da tổng hợp màu be trên fanpage là chất liệu gì vậy shop? Có chống nước được không ạ?')]),
  conv('c15', 'email', 'Mai Thanh Tùng', 'thanh.tung@example.com', 'Tiến độ hoàn tiền đơn DH-2690', [cu('Chào shop, đơn DH-2690 trả hàng từ ngày 20/12 mà mình vẫn chưa thấy tiền hoàn. Shop kiểm tra giúp mình nhé.'), ag('Chào anh Tùng, shop đã nhận kiện hàng trả về và đang kiểm tra tình trạng sản phẩm. Shop sẽ cập nhật cho anh trong hôm nay.')]),
  conv('c16', 'web', 'Đỗ Thị Mỹ Duyên', 'my.duyen@example.com', 'Đơn bị thiếu một món', [cu('Đơn DH-2695 mình nhận bị thiếu 1 hộp bút gel. Phiếu giao ghi 3 hộp nhưng trong thùng chỉ có 2 hộp.'), ag('Chào chị Duyên, xin lỗi chị vì sự cố này. Shop đã chuyển bộ phận kho kiểm tra lại và sẽ gửi bổ sung 1 hộp bút trong 2 ngày làm việc.')]),
  conv('c17', 'facebook', 'Phan Gia Khiêm', 'gia.khiem@example.com', 'Lỗi thanh toán ví điện tử', [cu('Mình thanh toán bằng ví điện tử, app báo thành công nhưng trang shop vẫn hiện chưa thanh toán.'), ag('Chào anh Khiêm, anh chụp giúp shop màn hình giao dịch trong ví. Shop kiểm tra ngay với đơn vị thanh toán.')]),
  conv('c18', 'zalo', 'Hồ Minh Châu', 'minh.chau@example.com', 'Hỏi kích thước chăn', [cu('Chăn 1m6 x 2m của shop có vừa giường 1m6 không ạ?'), ag('Chào bạn Châu, chăn 1m6 x 2m vừa giường 1m6 và phủ được nệm dày khoảng 20 cm. Bạn cần shop tư vấn thêm về màu không ạ?')]),
  conv('c19', 'email', 'Trương Quốc Việt', 'quoc.viet@example.com', 'Voucher không còn hiệu lực', [cu('Voucher VIP10 shop gửi qua email tháng trước mình dùng không được, báo đã hết hạn. Mình đang đặt đơn DH-2699, shop kiểm tra giúp mình nhé.'), ag('Chào anh Việt, voucher VIP10 đã hết hạn hôm 31/12. Shop đã gia hạn thêm 7 ngày cho tài khoản của anh, anh áp dụng lại giúp shop nhé.')]),
  conv('c20', 'web', 'Tạ Thanh Hương', 'thanh.huong@example.com', 'Máy xay bị lỗi khi vừa nhận', [cu('Máy xay sinh tố mình nhận hôm qua không chạy, bật lên có mùi khét. Mình muốn đổi cái mới.'), ag('Chào chị Hương, chị vui lòng ngừng dùng máy và gửi video ngắn lúc bật máy. Shop sẽ giao máy mới trong 2 ngày làm việc.')]),
  conv('c21', 'facebook', 'Nguyễn Hoài Nam', 'hoai.nam@example.com', 'Hỏi thời gian giao hàng', [cu('Shop ơi, đặt giao về Hà Nội thì mất bao lâu để nhận hàng vậy ạ?'), ag('Chào anh Nam, đơn giao về Hà Nội thường mất 2 đến 3 ngày làm việc. Anh gửi giúp shop mã đơn để kiểm tra chính xác hơn nhé.')]),
  conv('c22', 'zalo', 'Lương Ngọc Diệp', 'ngoc.diep@example.com', 'Bổ sung địa chỉ giao hàng', [cu('Mình đặt đơn DH-2711 nhưng quên ghi tầng và số nhà. Shop bổ sung giúp: tầng 5, số 12 đường Lê Lợi.'), ag('Chào chị Diệp, shop đã cập nhật ghi chú địa chỉ cho đơn DH-2711. Đơn sẽ được giao vào ngày mai, chị để ý điện thoại giúp shop nhé.')]),
  conv('c23', 'web', 'Đoàn Văn Tài', 'van.tai@example.com', 'Phí giao hàng đi Đà Nẵng', [cu('Shop có giao hàng ra Đà Nẵng không ạ, phí ship bao nhiêu?'), ag('Chào anh Tài, shop giao đến Đà Nẵng với phí 25.000 đ cho đơn dưới 300.000 đ. Đơn từ 300.000 đ trở lên được miễn phí giao.'), cu('Cảm ơn shop, mình đặt rồi ạ.'), ag('Dạ, cảm ơn anh đã ủng hộ shop!')], true),
  conv('c24', 'email', 'Nguyễn Thị Kim Oanh', 'kim.oanh@example.com', 'Hướng dẫn đổi mật khẩu', [cu('Mình muốn đổi mật khẩu tài khoản nhưng không thấy mục đổi mật khẩu trong trang cá nhân.'), ag('Chào chị Oanh, chị vào Tài khoản, chọn Bảo mật rồi bấm Đổi mật khẩu nhé. Nếu vẫn không thấy, shop gửi link đặt lại qua email cho chị.'), cu('Mình đổi được rồi, cảm ơn shop.'), ag('Shop rất vui được hỗ trợ chị!')], true),
  conv('c25', 'zalo', 'Phùng Anh Tuấn', 'anh.tuan@example.com', 'Hỏi voucher sinh nhật', [cu('Tuần này là sinh nhật mình, shop có voucher sinh nhật không ạ?'), ag('Chào anh Tuấn, shop tặng voucher 50.000 đ cho khách có sinh nhật trong tháng. Anh kiểm tra mục Ưu đãi trong tài khoản nhé.')], true),
  conv('c26', 'web', 'Lâm Mỹ Trinh', 'my.trinh@example.com', 'Kiểm tra tồn kho ga gối', [cu('Bộ ga gối cotton màu xanh còn hàng không shop?'), ag('Chào chị Trinh, bộ ga gối cotton xanh còn 4 bộ size 1m8 ạ. Chị đặt sớm để shop giữ hàng cho chị nhé.')], true),
  conv('c27', 'facebook', 'Cao Văn Sơn', 'van.son@example.com', 'Hủy đơn trước khi giao', [cu('Mình đặt nhầm sản phẩm, nhờ shop hủy đơn DH-2688 giúp mình.'), ag('Chào anh Sơn, shop đã hủy đơn DH-2688 theo yêu cầu. Tiền sẽ được hoàn về ví trong vòng 24 giờ.')], true),
  conv('c28', 'email', 'Đỗ Thanh Tâm', 'thanh.tam@example.com', 'Góp ý về đóng gói', [cu('Hàng nhận hôm nay rất đẹp, đóng gói cẩn thận.\n\nMình góp ý nhỏ là hộp hơi lớn so với sản phẩm, nếu được thì shop dùng hộp nhỏ hơn để tiết kiệm.'), ag('Cảm ơn chị Tâm đã góp ý, shop sẽ chuyển cho bộ phận đóng gói. Chúc chị một năm mới an lành!')], true),
];

// Fixed UUID (8-4-4-4-12 format, taken from sha256) so clientMessageId stays the same when running again
function uuidFrom(text) {
  const h = createHash('sha256').update(text).digest('hex');
  const variant = ((parseInt(h[16], 16) & 0x3) | 0x8).toString(16);
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-5${h.slice(13, 16)}-${variant}${h.slice(17, 20)}-${h.slice(20, 32)}`;
}

let cookie = '';
async function api(method, path, body, headers = {}) {
  const res = await fetch(new URL(path, base), {
    method,
    headers: { 'content-type': 'application/json', ...(cookie ? { cookie } : {}), ...headers },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  const data = text ? JSON.parse(text) : null;
  if (!res.ok) {
    const err = data?.error ?? {};
    throw new Error(`HTTP ${res.status} ${err.code ?? 'không_rõ'}: ${err.message ?? text}`);
  }
  return { status: res.status, data, res };
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// Find a message the customer sent in any ticket on the same channel; returns null if there is none yet
async function findCustomerMessage(c, body) {
  const tickets = [];
  let cursor = null;
  do {
    const query = new URLSearchParams({ customerEmail: c.email, limit: '100' });
    if (cursor) query.set('cursor', cursor);
    const page = (await api('GET', `/api/tickets?${query}`)).data;
    tickets.push(...page.tickets);
    cursor = page.nextCursor;
  } while (cursor);
  // A customer can have a closed ticket and an open ticket on the same channel, so all of them must be checked
  for (const t of tickets.filter((t) => t.channel === c.channel)) {
    const messages = (await api('GET', `/api/tickets/${t.id}/messages`)).data.messages;
    const m = messages.find((m) => m.direction === 'inbound' && m.body === body);
    if (m) return { ticketId: t.id, messageId: m.id };
  }
  return null;
}

// Messages go through the queue, so wait until the worker has written them
async function waitForCustomerMessage(c, body, turn) {
  const deadline = Date.now() + 15_000;
  for (;;) {
    const found = await findCustomerMessage(c, body);
    if (found) return found;
    if (Date.now() >= deadline) {
      throw new Error(`Hết 15 giây mà tin ${c.id} lượt ${turn} chưa xuất hiện. Kiểm tra log intake và worker.`);
    }
    await sleep(100);
  }
}

async function seedConversation(c) {
  let ticketId = null; // taken from the customer's message; the agent turns reuse it
  let lastId = null;
  let created = 0;
  for (let i = 0; i < c.turns.length; i++) {
    const turn = c.turns[i];
    if (turn.from === 'customer') {
      // If the message already exists, do not send it again. Sending again with the same externalId is also safe: the worker skips duplicates
      let found = await findCustomerMessage(c, turn.body);
      if (!found) {
        await api('POST', '/api/inbound/messages', {
          externalId: `demo-${c.id}-${i}`, channel: c.channel, customerEmail: c.email,
          customerName: c.name, subject: c.subject, body: turn.body,
        }, { 'X-Inbound-Token': INBOUND_TOKEN });
        created++;
        found = await waitForCustomerMessage(c, turn.body, i);
      }
      ticketId = found.ticketId;
      lastId = found.messageId;
    } else {
      // Sending again with the same clientMessageId returns 200 with the saved message
      const r = await api('POST', `/api/tickets/${ticketId}/messages`, {
        clientMessageId: uuidFrom(`demo-${c.id}-${i}`), body: turn.body,
      });
      lastId = r.data.message.id;
      if (r.status === 201) created++;
    }
  }
  if (!c.closed) return { created, closedNow: false };
  // Only close when a new message was just created, or when the ticket is still open and nobody has written after the last seeded message
  const ticket = (await api('GET', `/api/tickets/${ticketId}`)).data.ticket;
  const msgs = (await api('GET', `/api/tickets/${ticketId}/messages`)).data.messages;
  const nobodyAfter = msgs.at(-1)?.id === lastId;
  if (created === 0 && (ticket.status === 'closed' || !nobodyAfter)) return { created, closedNow: false };
  await api('PATCH', `/api/tickets/${ticketId}`, { status: 'closed' });
  return { created, closedNow: true };
}

async function main() {
  const login = await api('POST', '/api/auth/login', { email: AGENT_EMAIL, password: AGENT_PASSWORD });
  const session = login.res.headers.getSetCookie().find((c) => c.startsWith('session='));
  if (!session) throw new Error('Đăng nhập được nhưng không nhận cookie session');
  cookie = session.split(';')[0];

  let newMsgs = 0;
  let closedNow = 0;
  // Send in order so the message order and tickets stay stable
  for (const c of CONVERSATIONS) {
    const r = await seedConversation(c);
    newMsgs += r.created;
    if (r.closedNow) closedNow++;
    console.log(`- ${c.id} [${c.channel}] ${c.name}: ${r.created} tin mới${r.closedNow ? ', vừa đóng' : ''}`);
  }
  console.log(`Xong: ${CONVERSATIONS.length} hội thoại, ${newMsgs} tin nhắn mới, ${closedNow} ticket vừa đóng.`);
}

try {
  await main();
} catch (err) {
  console.error(`Lỗi: ${err.message}`);
  process.exit(1);
}
